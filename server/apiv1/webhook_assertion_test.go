package apiv1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestWebhookJSONAssertionLimitsConcurrentChecks(t *testing.T) {
	f := newVerificationFixture(t, "sms", "synthetic")
	ctx := context.Background()
	id, err := storage.StoreWebhookInEnvironment(ctx, f.environment, "POST", "/synthetic", "", nil, []byte(`{"state":"sent"}`), "application/json", "")
	if err != nil {
		t.Fatal(err)
	}
	request := func(requestCtx context.Context) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"pointer":"/state","expected_json":"\"sent\""}`)).WithContext(requestCtx)
		return mux.SetURLVars(r, map[string]string{"env": f.environment, "kind": "webhooks", "record": id})
	}
	principalContext := websession.WithPrincipal(ctx, f.principal)
	started, results, release := make(chan struct{}, 4), make(chan int, 4), make(chan struct{})
	firstDone := make(chan int, 1)
	firstContext, cancelFirst := context.WithCancel(principalContext)
	defer cancelFirst()
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	var wg sync.WaitGroup
	defer func() { unblock(); wg.Wait() }()
	for i := range 4 {
		requestCtx, done := principalContext, results
		if i == 0 {
			requestCtx, done = firstContext, firstDone
		}
		wg.Add(1)
		go func(requestCtx context.Context, done chan<- int) {
			defer wg.Done()
			w := httptest.NewRecorder()
			environmentWebhookJSONAssertion(w, request(requestCtx), func(ctx context.Context, body []byte, pointer string, expected []byte) (string, error) {
				started <- struct{}{}
				select {
				case <-release:
					return qa.CheckJSON(ctx, body, pointer, expected)
				case <-ctx.Done():
					return "", ctx.Err()
				}
			})
			done <- w.Code
		}(requestCtx, done)
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent check did not start")
		}
	}
	busy := httptest.NewRecorder()
	EnvironmentWebhookJSONAssertion(busy, request(principalContext))
	if busy.Code != http.StatusServiceUnavailable || busy.Header().Get("Retry-After") != "1" || strings.Contains(busy.Body.String(), "sent") {
		t.Fatalf("excess check returned %d", busy.Code)
	}
	headerRequest := func(requestCtx context.Context) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"X-Trace"}`)).WithContext(requestCtx)
		return mux.SetURLVars(r, map[string]string{"env": f.environment, "kind": "webhooks", "record": id})
	}
	headerBusy := httptest.NewRecorder()
	EnvironmentWebhookHeaderAssertion(headerBusy, headerRequest(principalContext))
	if headerBusy.Code != http.StatusServiceUnavailable || headerBusy.Header().Get("Retry-After") != "1" {
		t.Fatalf("header check did not share the resource limit: %d", headerBusy.Code)
	}
	token, _, err := storage.IssueServiceToken(ctx, f.environment, "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.RevokeServiceToken(ctx, f.environment, token.ID); err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: f.environment, Role: token.Role}
	denied := httptest.NewRecorder()
	EnvironmentWebhookJSONAssertion(denied, request(websession.WithServicePrincipal(ctx, service)))
	if denied.Code != http.StatusNotFound || denied.Header().Get("Retry-After") != "" {
		t.Fatalf("revoked identity received capacity response: %d", denied.Code)
	}
	cancelFirst()
	select {
	case status := <-firstDone:
		if status == http.StatusOK {
			t.Fatal("canceled check returned success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled check did not finish")
	}
	retryWhileHeld := httptest.NewRecorder()
	EnvironmentWebhookJSONAssertion(retryWhileHeld, request(principalContext))
	if retryWhileHeld.Code != http.StatusOK {
		t.Fatalf("canceled check did not release capacity: %d", retryWhileHeld.Code)
	}
	headerRetry := httptest.NewRecorder()
	EnvironmentWebhookHeaderAssertion(headerRetry, headerRequest(principalContext))
	if headerRetry.Code != http.StatusOK || !strings.Contains(headerRetry.Body.String(), `"reason":"missing"`) {
		t.Fatalf("header check did not recover capacity: %d", headerRetry.Code)
	}
	unblock()
	for range 3 {
		select {
		case status := <-results:
			if status != http.StatusOK {
				t.Fatalf("admitted check returned %d", status)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("admitted check did not finish")
		}
	}
	retry := httptest.NewRecorder()
	EnvironmentWebhookJSONAssertion(retry, request(principalContext))
	if retry.Code != http.StatusOK || !strings.Contains(retry.Body.String(), `"matched":true`) {
		t.Fatalf("check after release returned %d", retry.Code)
	}
}
