package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestAIResponsesDiscloseTruncatedInput(t *testing.T) {
	setup()
	defer storage.Close()
	previousAI, previousCatalog := config.AI, config.AICatalog
	defer func() { config.AI, config.AICatalog = previousAI, previousCatalog }()
	inputs := make(chan string, 10)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) != 2 {
			t.Error("invalid provider request")
			http.Error(w, "invalid fixture", http.StatusBadRequest)
			return
		}
		inputs <- payload.Messages[1].Content
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"Synthetic result"}}]}`))
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
	var err error
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic AI input")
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
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("environment: %v", err)
	}
	const limit = 16 << 10
	const prefix = "POST /example\n\n"
	cases := []struct {
		name, body string
		truncated  bool
	}{
		{"short", "Synthetic short content", false},
		{"exact byte limit", strings.Repeat("x", limit-len(prefix)), false},
		{"split Arabic character", strings.Repeat("x", limit-len(prefix)-1) + "ي-tail-marker", true},
	}
	router := apiRoutes()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, err := storage.StoreWebhookInEnvironment(ctx, environments[0].ID, "POST", "/example", "", nil, []byte(tc.body), "text/plain", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, action := range []string{"summary", "test-ideas"} {
				r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+environments[0].ID+"/webhooks/"+id+"/"+action, nil)
				r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: "alice"}))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				var result map[string]any
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
					t.Fatalf("%s returned HTTP %d", action, w.Code)
				}
				truncated, ok := result["input_truncated"].(bool)
				if !ok || truncated != tc.truncated {
					t.Errorf("%s did not report input truncation accurately", action)
				}
				input := <-inputs
				if !utf8.ValidString(input) || strings.Contains(input, "tail-marker") || strings.Contains(input, "[Content truncated]") != tc.truncated {
					t.Errorf("%s sent incorrect bounded input", action)
				}
			}
		})
	}
}
