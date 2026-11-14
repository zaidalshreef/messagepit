package apiv1

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/htmlcheck"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestImageAlternativesCapacityAndAccess(t *testing.T) {
	f := newVerificationFixture(t, "messages", "synthetic")
	ctx := context.Background()
	principalContext := websession.WithPrincipal(ctx, f.principal)
	request := func(requestCtx context.Context) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(requestCtx)
		return mux.SetURLVars(r, map[string]string{"env": f.environment, "kind": "messages", "record": f.record})
	}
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
			environmentEmailImageAlternatives(w, request(requestCtx), func(ctx context.Context, _ string) (htmlcheck.ImageAlternatives, error) {
				started <- struct{}{}
				select {
				case <-release:
					return htmlcheck.ImageAlternatives{}, nil
				case <-ctx.Done():
					return htmlcheck.ImageAlternatives{}, ctx.Err()
				}
			})
			done <- w.Code
		}(requestCtx, done)
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("inspection did not reach the gate")
		}
	}
	busy := httptest.NewRecorder()
	EnvironmentEmailImageAlternatives(busy, request(principalContext))
	if busy.Code != http.StatusServiceUnavailable || busy.Header().Get("Retry-After") != "1" || !strings.Contains(busy.Body.String(), "retry") {
		t.Fatalf("busy inspection = %d", busy.Code)
	}
	standalone := func() *http.Request {
		return mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/", nil), map[string]string{"id": f.record})
	}
	busyStandalone := httptest.NewRecorder()
	EmailImageAlternatives(busyStandalone, standalone())
	if busyStandalone.Code != http.StatusServiceUnavailable || busyStandalone.Header().Get("Retry-After") != "1" {
		t.Fatalf("standalone inspection did not share the capacity limit: %d", busyStandalone.Code)
	}
	deniedWhileBusy := httptest.NewRecorder()
	imageAlternatives(deniedWhileBusy, request(principalContext), f.record, func() bool {
		http.NotFound(deniedWhileBusy, request(principalContext))
		return false
	}, htmlcheck.InspectImageAlternatives)
	if deniedWhileBusy.Code != http.StatusNotFound || deniedWhileBusy.Header().Get("Retry-After") != "" {
		t.Fatalf("access revoked at capacity recheck received a busy response: %d", deniedWhileBusy.Code)
	}
	token, _, err := storage.IssueServiceToken(ctx, f.environment, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.RevokeServiceToken(ctx, f.environment, token.ID); err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: f.environment, Role: token.Role}
	denied := httptest.NewRecorder()
	EnvironmentEmailImageAlternatives(denied, request(websession.WithServicePrincipal(ctx, service)))
	if denied.Code != http.StatusNotFound || denied.Header().Get("Retry-After") != "" {
		t.Fatalf("revoked identity received capacity response: %d", denied.Code)
	}
	cancelFirst()
	select {
	case status := <-firstDone:
		if status == http.StatusOK {
			t.Fatal("canceled inspection succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled inspection did not finish")
	}
	retry := httptest.NewRecorder()
	EnvironmentEmailImageAlternatives(retry, request(principalContext))
	if retry.Code != http.StatusOK {
		t.Fatalf("canceled inspection did not release capacity: %d", retry.Code)
	}
	standaloneRetry := httptest.NewRecorder()
	EmailImageAlternatives(standaloneRetry, standalone())
	if standaloneRetry.Code != http.StatusOK {
		t.Fatalf("standalone inspection did not recover capacity: %d", standaloneRetry.Code)
	}
	unblock()
	for range 3 {
		select {
		case status := <-results:
			if status != http.StatusOK {
				t.Fatalf("admitted inspection = %d", status)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("inspection did not finish")
		}
	}

	failed := httptest.NewRecorder()
	environmentEmailImageAlternatives(failed, request(principalContext), func(context.Context, string) (htmlcheck.ImageAlternatives, error) {
		return htmlcheck.ImageAlternatives{}, errors.New("synthetic parser failure")
	})
	if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic parser failure") {
		t.Fatalf("failed inspection = %d", failed.Code)
	}
	missing := httptest.NewRecorder()
	imageAlternatives(missing, request(principalContext), "missing", nil, htmlcheck.InspectImageAlternatives)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing email = %d", missing.Code)
	}
	retry = httptest.NewRecorder()
	EnvironmentEmailImageAlternatives(retry, request(principalContext))
	if retry.Code != http.StatusOK {
		t.Fatalf("inspection did not recover after failures: %d", retry.Code)
	}

	revoked := httptest.NewRecorder()
	environmentEmailImageAlternatives(revoked, request(principalContext), func(context.Context, string) (htmlcheck.ImageAlternatives, error) {
		if err := storage.RevokeProjectRole(ctx, f.project.ID, f.principal.Issuer, f.principal.Subject); err != nil {
			t.Error(err)
		}
		return htmlcheck.ImageAlternatives{Images: 1, MissingAlt: []int{1}}, nil
	})
	if revoked.Code != http.StatusNotFound || strings.Contains(revoked.Body.String(), "missing_alt") {
		t.Fatalf("revoked inspection exposed data: %d", revoked.Code)
	}
}
