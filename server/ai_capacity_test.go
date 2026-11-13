package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestAIRequestsLimitConcurrentWork(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "ai-capacity.db"))
	setup()
	defer storage.Close()
	previousAI, previousCatalog := config.AI, config.AICatalog
	defer func() { config.AI, config.AICatalog = previousAI, previousCatalog }()

	entered := make(chan struct{}, 20)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var calls atomic.Int32
	var fail atomic.Bool
	providerHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		select {
		case <-release:
			if fail.Load() {
				http.Error(w, "synthetic provider failure", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"synthetic result"}}]}`))
		case <-r.Context().Done():
		}
	})
	providerA := httptest.NewServer(providerHandler)
	providerB := httptest.NewServer(providerHandler)
	defer providerA.Close()
	defer providerB.Close()

	catalogPath := filepath.Join(t.TempDir(), "providers.json")
	catalogJSON := fmt.Sprintf(`{"providers":[{"id":"one","name":"First","type":"local","base_url":%q,"models":[{"id":"model-one"}]},{"id":"two","name":"Second","type":"local","base_url":%q,"models":[{"id":"model-two"}]}]}`, providerA.URL+"/v1", providerB.URL+"/v1")
	if err := os.WriteFile(catalogPath, []byte(catalogJSON), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	config.AICatalog, err = ai.LoadCatalog(catalogPath, ai.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic AI capacity")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", subject); err != nil {
			t.Fatal(err)
		}
	}
	if err := storage.GrantProjectRole(ctx, project.ID, "test-issuer", "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("synthetic environment was not created")
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, environments[0].ID, "POST", "/synthetic", "", nil, []byte("synthetic payload"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/environments/" + environments[0].ID + "/webhooks/" + id + "/"
	router := apiRoutes()
	request := func(requestCtx context.Context, subject, action, choice string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, base+action, strings.NewReader(choice))
		r = r.WithContext(websession.WithPrincipal(requestCtx, websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	parent, cancelAll := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancelAll(); unblock(); workers.Wait() }()
	start := func(requestCtx context.Context, action, choice string) <-chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)
		workers.Add(1)
		go func() { defer workers.Done(); done <- request(requestCtx, "alice", action, choice) }()
		return done
	}
	awaitProvider := func() {
		t.Helper()
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("request did not reach the synthetic provider")
		}
	}
	firstContext, cancelFirst := context.WithCancel(parent)
	defer cancelFirst()
	choices := []string{`{"provider":"one","model":"model-one"}`, `{"provider":"two","model":"model-two"}`}
	results := []<-chan *httptest.ResponseRecorder{start(firstContext, "summary", choices[0])}
	for i := 1; i < 4; i++ {
		action := "summary"
		if i%2 == 1 {
			action = "test-ideas"
		}
		results = append(results, start(parent, action, choices[i%2]))
	}
	for i := 0; i < 4; i++ {
		awaitProvider()
	}
	limitedCtx, cancelLimited := context.WithTimeout(parent, time.Second)
	limited := request(limitedCtx, "alice", "summary", choices[0])
	cancelLimited()
	if limited.Code != http.StatusServiceUnavailable || limited.Header().Get("Retry-After") != "1" || limited.Header().Get("Cache-Control") != "no-store" || strings.Contains(limited.Body.String(), "synthetic payload") || calls.Load() != 4 {
		t.Fatalf("saturated request: HTTP %d, retry header %q, provider calls %d", limited.Code, limited.Header().Get("Retry-After"), calls.Load())
	}
	if denied := request(parent, "bob", "summary", choices[0]); denied.Code != http.StatusNotFound || calls.Load() != 4 {
		t.Fatal("ungranted request was not denied before capacity handling")
	}
	token, _, err := storage.IssueServiceToken(parent, environments[0].ID, "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.RevokeServiceToken(parent, environments[0].ID, token.ID); err != nil {
		t.Fatal(err)
	}
	serviceContext := websession.WithServicePrincipal(parent, websession.ServicePrincipal{
		ID: token.ID, EnvironmentID: environments[0].ID, Role: token.Role,
	})
	serviceRequest := httptest.NewRequest(http.MethodPost, base+"summary", strings.NewReader(choices[0])).WithContext(serviceContext)
	serviceResponse := httptest.NewRecorder()
	router.ServeHTTP(serviceResponse, serviceRequest)
	if serviceResponse.Code != http.StatusNotFound || serviceResponse.Header().Get("Retry-After") != "" || calls.Load() != 4 {
		t.Fatalf("revoked identity received capacity response: HTTP %d", serviceResponse.Code)
	}
	cancelFirst()
	select {
	case response := <-results[0]:
		if response.Code == http.StatusOK {
			t.Fatal("canceled request returned a result")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled request did not release its slot")
	}
	replacement := start(parent, "test-ideas", choices[1])
	awaitProvider()
	unblock()
	for _, result := range append(results[1:], replacement) {
		select {
		case response := <-result:
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "synthetic result") {
				t.Fatalf("admitted request failed: HTTP %d", response.Code)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("admitted request did not finish")
		}
	}
	fail.Store(true)
	if response := request(parent, "alice", "summary", choices[0]); response.Code != http.StatusBadGateway {
		t.Fatalf("provider failure: HTTP %d", response.Code)
	}
	fail.Store(false)
	if response := request(parent, "alice", "test-ideas", choices[1]); response.Code != http.StatusOK {
		t.Fatalf("capacity did not recover after provider failure: HTTP %d", response.Code)
	}
}
