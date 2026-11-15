package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	_ "modernc.org/sqlite"
)

func TestScopedWebhookSchemaAssertion(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldLocal, oldOpen := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldRoot, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-schema.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Schema checks")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://identity.example.test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var envs []string
	for i, name := range []string{"Allowed", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("missing synthetic environment")
		}
		envs = append(envs, environments[0].ID)
	}
	store := func(env, body string) string {
		t.Helper()
		id, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic", "", nil, []byte(body), "application/json", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := store(envs[0], `{"state":"sent","private":"synthetic-secret","count":9007199254740993}`)
	other := store(envs[1], `{"state":"sent","private":"other-secret"}`)
	duplicate := store(envs[0], `{"state":"sent","state":"failed"}`)
	large := store(envs[0], `"`+strings.Repeat("x", 65536)+`"`)
	corrupt := store(envs[0], `{"state":"sent"}`)
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE webhook_requests SET BodySize = 0 WHERE ID = ?`, corrupt); err != nil {
		t.Fatal(err)
	}
	db.Close()
	token, _, err := storage.IssueServiceToken(ctx, envs[0], "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: envs[0], Role: token.Role}
	router := apiRoutes()
	request := func(env, id, subject, schema string, asService bool) *httptest.ResponseRecorder {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"schema_json": schema})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/webhooks/"+id+"/assert-schema", strings.NewReader(string(payload)))
		if asService {
			r = r.WithContext(websession.WithServicePrincipal(r.Context(), service))
		} else {
			r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		name, id, schema, reason string
		status                   int
		service                  bool
	}{
		{"match", first, `{"type":"object","properties":{"count":{"minimum":9007199254740993}},"required":["state"]}`, "match", 200, false},
		{"mismatch", first, `{"type":"object","properties":{"count":{"maximum":9007199254740992}}}`, "mismatch", 200, true},
		{"reference unavailable", first, `{"$ref":"https://example.test/synthetic-secret"}`, "", 400, false},
		{"unknown keyword", first, `{"requried":["synthetic-secret"]}`, "", 400, false},
		{"overlarge length", first, `{"minLength":18446744073709551616}`, "", 400, false},
		{"duplicate document", duplicate, `{}`, "", 422, false},
		{"oversized document", large, `{}`, "", 422, false},
		{"inconsistent stored length", corrupt, `{}`, "", 422, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(envs[0], tc.id, viewer, tc.schema, tc.service)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "synthetic-secret") {
				t.Fatalf("schema check returned %d or exposed private content: %s", w.Code, w.Body.String())
			}
			if tc.status == 200 {
				var got struct {
					Matched bool   `json:"matched"`
					Reason  string `json:"reason"`
				}
				if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Reason != tc.reason || got.Matched != (tc.reason == "match") {
					t.Fatal("invalid result")
				}
			}
		})
	}
	for _, tc := range []struct{ env, id, subject string }{
		{envs[0], other, viewer}, {envs[1], other, viewer}, {envs[0], first, "outsider"}, {envs[0], "latest", viewer},
	} {
		w := request(tc.env, tc.id, tc.subject, `{}`, false)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("cross-scope check returned %d", w.Code)
		}
	}
	if err := storage.RevokeServiceToken(ctx, envs[0], token.ID); err != nil {
		t.Fatal(err)
	}
	if got := request(envs[0], first, viewer, `{}`, true).Code; got != http.StatusNotFound {
		t.Fatalf("revoked identity returned %d", got)
	}
}
