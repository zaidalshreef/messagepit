package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestAISummaryRequiresProjectAccessAndSendsOnlySelectedContent(t *testing.T) {
	setup()
	defer storage.Close()
	previous, previousCatalog := config.AI, config.AICatalog
	defer func() { config.AI, config.AICatalog = previous, previousCatalog }()
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "selected-payload") || strings.Contains(string(body), "header-secret") || strings.Contains(string(body), "query-secret") {
			t.Errorf("AI received unexpected data: %s", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"QA summary"}}]}`))
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
	var err error
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "AI test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, "https://id.example", subject); err != nil {
			t.Fatal(err)
		}
	}
	if err := storage.GrantProjectRole(ctx, project.ID, "https://id.example", "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environments: %+v %v", envs, err)
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/example", "secret=query-secret", map[string][]string{"X-Secret": {"header-secret"}}, []byte("selected-payload"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(env, subject string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/webhooks/"+id+"/summary", nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "https://id.example", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request(envs[0].ID, "bob"); w.Code != http.StatusNotFound {
		t.Fatalf("ungranted member requested a summary: %d", w.Code)
	}
	if w := request(storage.LegacyEnvironmentID, "alice"); w.Code != http.StatusNotFound || calls.Load() != 0 {
		t.Fatalf("cross-environment request reached AI: %d calls=%d", w.Code, calls.Load())
	}
	w := request(envs[0].ID, "alice")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "QA summary") || w.Header().Get("Cache-Control") != "no-store" || calls.Load() != 1 {
		t.Fatalf("authorized summary: %d %s calls=%d", w.Code, w.Body.String(), calls.Load())
	}
}

func TestAIProviderSelectionRequiresApprovedScopedChoice(t *testing.T) {
	setup()
	defer storage.Close()
	previousAI, previousCatalog := config.AI, config.AICatalog
	t.Cleanup(func() { config.AI, config.AICatalog = previousAI, previousCatalog })
	config.AI = ai.Config{}
	var callsA, callsB atomic.Int32
	providerA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callsA.Add(1)
		var input map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("invalid AI request: %v", err)
		}
		if r.Header.Get("Authorization") != "Bearer private-test-key" || string(input["model"]) != `"first"` || string(input["chat_template_kwargs"]) != `{"enable_thinking":false}` || !strings.Contains(string(input["messages"]), "selected-payload") || strings.Contains(string(input["messages"]), "header-secret") || strings.Contains(string(input["messages"]), "query-secret") {
			t.Error("first provider received incorrect settings or content")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"First summary"}}]}`))
	}))
	defer providerA.Close()
	providerB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callsB.Add(1)
		var input map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || string(input["model"]) != `"second"` || r.Header.Get("Authorization") != "" {
			t.Error("second provider received incorrect settings")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"Second summary"}}]}`))
	}))
	defer providerB.Close()
	path := filepath.Join(t.TempDir(), "providers.json")
	document := fmt.Sprintf(`{"providers":[{"id":"one","name":"First provider","type":"local","base_url":%q,"api_key_env":"MP_AI_KEY_ONE","models":[{"id":"first","disable_thinking":true}]},{"id":"two","name":"Second provider","type":"local","base_url":%q,"models":[{"id":"second"}]}]}`, providerA.URL+"/v1", providerB.URL+"/v1")
	if err := os.WriteFile(path, []byte(document), 0600); err != nil {
		t.Fatal(err)
	}
	catalog, err := ai.LoadCatalog(path, ai.Config{}, func(name string) (string, bool) {
		return "private-test-key", name == "MP_AI_KEY_ONE"
	})
	if err != nil {
		t.Fatal(err)
	}
	config.AICatalog = catalog
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "AI selection")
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
		t.Fatal("project environment was not created")
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/example", "secret=query-secret", map[string][]string{"X-Secret": {"header-secret"}}, []byte("selected-payload"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/environments/" + envs[0].ID
	router := apiRoutes()
	request := func(method, path, subject, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	status := request(http.MethodGet, base+"/ai", "alice", "")
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"enabled":true`) || !strings.Contains(status.Body.String(), "First provider") || strings.Contains(status.Body.String(), "private-test-key") || strings.Contains(status.Body.String(), "MP_AI_KEY_ONE") || status.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("approved choices were unavailable or exposed secret configuration")
	}
	if w := request(http.MethodGet, base+"/ai", "bob", ""); w.Code != http.StatusNotFound {
		t.Fatalf("ungranted user listed providers: %d", w.Code)
	}
	summaryPath := base + "/webhooks/" + id + "/summary"
	for _, tc := range []struct {
		subject, body string
		want          int
	}{
		{"bob", `{"provider":"one","model":"first"}`, http.StatusNotFound},
		{"alice", "", http.StatusBadRequest},
		{"alice", `{"provider":"one","model":"unapproved"}`, http.StatusBadRequest},
		{"alice", `{"provider":"one"}`, http.StatusBadRequest},
		{"alice", `{"provider":"one","model":"first","url":"https://attacker.example"}`, http.StatusBadRequest},
		{"alice", `{"provider":"one","model":"first"}{}`, http.StatusBadRequest},
		{"alice", strings.Repeat("x", 20<<10), http.StatusBadRequest},
	} {
		if w := request(http.MethodPost, summaryPath, tc.subject, tc.body); w.Code != tc.want {
			t.Errorf("invalid summary choice returned %d, want %d", w.Code, tc.want)
		}
	}
	if callsA.Load() != 0 || callsB.Load() != 0 {
		t.Fatal("an unauthorized or unapproved request reached a provider")
	}
	first := request(http.MethodPost, summaryPath, "alice", `{"provider":"one","model":"first"}`)
	second := request(http.MethodPost, summaryPath, "alice", `{"provider":"two","model":"second"}`)
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), "First summary") || second.Code != http.StatusOK || !strings.Contains(second.Body.String(), "Second summary") || callsA.Load() != 1 || callsB.Load() != 1 {
		t.Fatal("approved selections did not reach their intended providers")
	}
}
