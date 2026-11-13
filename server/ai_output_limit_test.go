package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestAIOutputLimitFailsSafelyAndRecovers(t *testing.T) {
	setup()
	defer storage.Close()
	oldAI, oldCatalog := config.AI, config.AICatalog
	t.Cleanup(func() { config.AI, config.AICatalog = oldAI, oldCatalog })
	var large atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		content := "Synthetic retry result"
		if large.Load() {
			content = "synthetic-output-marker" + strings.Repeat("x", 32<<10)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": content}}},
		})
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model", APIKey: "synthetic-provider-key"}
	var err error
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "AI output test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, "test-issuer", "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("project environment was not created")
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/example", "", nil, []byte("synthetic selected content"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(action string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+envs[0].ID+"/webhooks/"+id+"/"+action, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: "alice"}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, action := range []string{"summary", "test-ideas"} {
		t.Run(action, func(t *testing.T) {
			large.Store(true)
			failure := request(action)
			if failure.Code != http.StatusBadGateway || failure.Header().Get("Cache-Control") != "no-store" ||
				strings.Contains(failure.Body.String(), "synthetic-output-marker") || strings.Contains(failure.Body.String(), "synthetic-provider-key") ||
				strings.Contains(failure.Body.String(), "synthetic selected content") {
				t.Fatalf("oversized provider output did not fail safely: HTTP %d", failure.Code)
			}
			large.Store(false)
			retry := request(action)
			if retry.Code != http.StatusOK || !strings.Contains(retry.Body.String(), "Synthetic retry result") {
				t.Fatalf("retry after oversized output returned HTTP %d", retry.Code)
			}
		})
	}
}
