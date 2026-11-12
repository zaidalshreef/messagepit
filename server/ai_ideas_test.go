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

func TestAITestIdeasAreScopedAndUseSelectedProvider(t *testing.T) {
	setup()
	defer storage.Close()
	previousAI, previousCatalog := config.AI, config.AICatalog
	defer func() { config.AI, config.AICatalog = previousAI, previousCatalog }()
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var payload struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) != 2 {
			t.Error("invalid provider request")
		} else if !strings.Contains(payload.Messages[0].Content, "untrusted data") ||
			!strings.Contains(payload.Messages[1].Content, "selected-payload") ||
			strings.Contains(payload.Messages[1].Content, "header-secret") ||
			strings.Contains(payload.Messages[1].Content, "query-secret") {
			t.Error("provider received incorrect instructions or fields")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"Check the expected response"}}]}`))
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
	var err error
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "AI test ideas")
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
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environments: %v", err)
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/example", "secret=query-secret", map[string][]string{"X-Secret": {"header-secret"}}, []byte("selected-payload"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(environment, subject, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+environment+"/webhooks/"+id+"/test-ideas", strings.NewReader(body))
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		environment, subject, body string
		want                       int
	}{
		{envs[0].ID, "bob", "", http.StatusNotFound},
		{storage.LegacyEnvironmentID, "alice", "", http.StatusNotFound},
		{envs[0].ID, "alice", `{"provider":"unknown","model":"test-model"}`, http.StatusBadRequest},
		{envs[0].ID, "alice", `{"url":"https://attacker.example"}`, http.StatusBadRequest},
	} {
		if w := request(tc.environment, tc.subject, tc.body); w.Code != tc.want {
			t.Errorf("request returned %d, want %d", w.Code, tc.want)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unauthorized or unapproved request reached a provider")
	}
	w := request(envs[0].ID, "alice", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ideas":"Check the expected response"`) || w.Header().Get("Cache-Control") != "no-store" || calls.Load() != 1 {
		t.Fatalf("authorized test ideas: %d %s calls=%d", w.Code, w.Body.String(), calls.Load())
	}
}
