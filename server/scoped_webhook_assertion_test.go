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

func TestScopedWebhookJSONAssertion(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-assertion.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Webhook assertion")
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
			t.Fatal("synthetic environment missing")
		}
		envs = append(envs, environments[0].ID)
	}
	store := func(env string, body []byte) string {
		t.Helper()
		id, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic", "", nil, body, "application/json", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := store(envs[0], []byte(`{"state":"sent","count":9007199254740993,"private":"synthetic-secret"}`))
	other := store(envs[1], []byte(`{"state":"sent","private":"other-secret"}`))
	duplicate := store(envs[0], []byte(`{"state":"sent","state":"failed"}`))
	invalid := store(envs[0], []byte{0xff, 0x00})
	large := store(envs[0], []byte(`"`+strings.Repeat("x", 1<<20)+`"`))
	corrupt := store(envs[0], []byte(`{"state":"sent"}`))
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET BodySize = 0 WHERE ID = ?`, corrupt); err != nil {
		database.Close()
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	token, _, err := storage.IssueServiceToken(ctx, envs[0], "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: envs[0], Role: token.Role}
	router := apiRoutes()
	request := func(env, id, subject, body string, serviceAuth bool) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/webhooks/"+id+"/assert-json", strings.NewReader(body))
		if serviceAuth {
			r = r.WithContext(websession.WithServicePrincipal(r.Context(), service))
		} else {
			r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		name, id, body, result string
		status                 int
		service                bool
	}{
		{"match", first, `{"pointer":"/state","expected_json":"\"sent\""}`, "match", 200, false},
		{"mismatch", first, `{"pointer":"/state","expected_json":"\"failed\""}`, "mismatch", 200, false},
		{"missing", first, `{"pointer":"/missing","expected_json":"null"}`, "missing", 200, false},
		{"precise number", first, `{"pointer":"/count","expected_json":"9007199254740992"}`, "mismatch", 200, true},
		{"duplicate body", duplicate, `{"pointer":"/state","expected_json":"\"sent\""}`, "", 422, false},
		{"binary body", invalid, `{"pointer":"","expected_json":"null"}`, "", 422, false},
		{"large body", large, `{"pointer":"","expected_json":"null"}`, "", 422, false},
		{"inconsistent body size", corrupt, `{"pointer":"/state","expected_json":"\"sent\""}`, "", 422, false},
		{"bad pointer", first, `{"pointer":"/bad~2","expected_json":"null"}`, "", 400, false},
		{"bad expectation", first, `{"pointer":"","expected_json":"1 2"}`, "", 400, false},
		{"missing field", first, `{"pointer":""}`, "", 400, false},
		{"unknown field", first, `{"pointer":"","expected_json":"null","extra":1}`, "", 400, false},
		{"duplicate field", first, `{"pointer":"","pointer":"/state","expected_json":"null"}`, "", 400, false},
		{"large request", first, `{"pointer":"","expected_json":"` + strings.Repeat("x", 17<<10) + `"}`, "", 400, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(envs[0], tc.id, viewer, tc.body, tc.service)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "synthetic-secret") {
				t.Fatalf("assertion returned HTTP %d or exposed content", w.Code)
			}
			if tc.status == 200 {
				var result struct {
					Matched bool   `json:"matched"`
					Reason  string `json:"reason"`
				}
				if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Reason != tc.result || result.Matched != (tc.result == "match") {
					t.Fatalf("unexpected result for %s", tc.name)
				}
			}
		})
	}
	valid := `{"pointer":"/state","expected_json":"\"sent\""}`
	for _, tc := range []struct{ env, id, subject string }{
		{envs[0], other, viewer}, {envs[1], other, viewer}, {envs[1], first, viewer},
		{envs[0], first, "outsider"}, {envs[0], "missing", viewer}, {envs[0], "latest", viewer},
	} {
		w := request(tc.env, tc.id, tc.subject, valid, false)
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("cross-scope assertion returned HTTP %d", w.Code)
		}
	}
	if err := storage.RevokeServiceToken(ctx, envs[0], token.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(envs[0], first, viewer, valid, true); w.Code != http.StatusNotFound {
		t.Fatalf("revoked service identity returned HTTP %d", w.Code)
	}
}
