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

func TestScopedWebhookHeaderAssertion(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-header-assertion.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Header assertion")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://identity.example.test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var envs []string
	for index, name := range []string{"Allowed", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("fixture environment missing")
		}
		envs = append(envs, environments[0].ID)
	}
	store := func(env string, headers map[string][]string) string {
		t.Helper()
		id, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic", "", headers, []byte{0xff, 0x00}, "application/octet-stream", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := store(envs[0], map[string][]string{"X-Trace": {"alpha-secret", "beta-secret"}, "x-trace": {"third-secret"}, "X-Empty": {""}, "Authorization": {"Bearer old-secret"}})
	other := store(envs[1], map[string][]string{"X-Trace": {"other-secret"}})
	observedHost := store(envs[0], nil)
	unicodeHost := store(envs[0], nil)
	legacyHost := store(envs[0], map[string][]string{"hOsT": {"legacy.example.test"}})
	invalidHost := store(envs[0], nil)
	corrupt := store(envs[0], map[string][]string{"X-Trace": {"ignored"}})
	oversized := store(envs[0], map[string][]string{"X-Trace": {"ignored"}})
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, `{"X-Trace":["alpha-secret"],"X-Trace":["beta-secret"]}`, corrupt); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, strings.Repeat(" ", 8<<20+1), oversized); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET Authority = ? WHERE ID = ?`, "observed.example.test:8080", observedHost); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET Authority = ? WHERE ID = ?`, "例子.test", unicodeHost); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET Authority = ? WHERE ID = ?`, "bad\r\nhost", invalidHost); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE webhook_requests SET Authority = ? WHERE ID = ?`, "different.example.test", legacyHost); err != nil {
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
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/webhooks/"+id+"/assert-header", strings.NewReader(body))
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
		{"present", first, `{"name":"x-trace"}`, "match", 200, false},
		{"second value", first, `{"name":"X-TRACE","value":"beta-secret"}`, "match", 200, false},
		{"different case field", first, `{"name":"X-Trace","value":"third-secret"}`, "match", 200, true},
		{"value is case sensitive", first, `{"name":"X-Trace","value":"BETA-SECRET"}`, "mismatch", 200, false},
		{"empty value", first, `{"name":"X-Empty","value":""}`, "match", 200, false},
		{"missing", first, `{"name":"X-Absent"}`, "missing", 200, false},
		{"observed host present", observedHost, `{"name":"Host"}`, "match", 200, false},
		{"observed host exact", observedHost, `{"name":"hOSt","value":"observed.example.test:8080"}`, "match", 200, true},
		{"observed host mismatch", observedHost, `{"name":"HOST","value":"other.example.test"}`, "mismatch", 200, false},
		{"absolute-form unicode host", unicodeHost, `{"name":"Host","value":"例子.test"}`, "match", 200, false},
		{"old unknown host", first, `{"name":"Host"}`, "", 422, false},
		{"legacy captured host", legacyHost, `{"name":"host","value":"legacy.example.test"}`, "match", 200, false},
		{"legacy host mismatch", legacyHost, `{"name":"Host","value":"other.example.test"}`, "mismatch", 200, false},
		{"legacy host takes precedence", legacyHost, `{"name":"Host","value":"different.example.test"}`, "mismatch", 200, false},
		{"invalid authority", invalidHost, `{"name":"Host"}`, "", 422, false},
		{"redacted authorization", first, `{"name":"authorization","value":"Bearer old-secret"}`, "", 400, false},
		{"redacted cookie", first, `{"name":"COOKIE"}`, "", 400, false},
		{"redacted proxy authorization", first, `{"name":"Proxy-Authorization"}`, "", 400, false},
		{"invalid field name", first, `{"name":"bad name"}`, "", 400, false},
		{"missing field", first, `{}`, "", 400, false},
		{"unknown field", first, `{"name":"X-Trace","extra":1}`, "", 400, false},
		{"null value", first, `{"name":"X-Trace","value":null}`, "", 400, false},
		{"duplicate field", first, `{"name":"x-a","name":"X-Trace"}`, "", 400, false},
		{"invalid value", first, `{"name":"X-Trace","value":"one\r\ntwo"}`, "", 400, false},
		{"large value", first, `{"name":"X-Trace","value":"` + strings.Repeat("x", 2049) + `"}`, "", 400, false},
		{"large request", first, `{"name":"X-Trace"}` + strings.Repeat(" ", 8192), "", 400, false},
		{"ambiguous stored header", corrupt, `{"name":"X-Trace","value":"beta-secret"}`, "", 422, false},
		{"oversized stored headers", oversized, `{"name":"X-Trace"}`, "", 422, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(envs[0], tc.id, viewer, tc.body, tc.service)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("header check returned HTTP %d or exposed content", w.Code)
			}
			if tc.status == http.StatusOK {
				var result struct {
					Matched bool   `json:"matched"`
					Reason  string `json:"reason"`
				}
				if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Reason != tc.result || result.Matched != (tc.result == "match") {
					t.Fatal("unexpected check result")
				}
			}
		})
	}
	valid := `{"name":"X-Trace","value":"beta-secret"}`
	for _, tc := range []struct{ env, id, subject string }{
		{envs[0], other, viewer}, {envs[1], other, viewer}, {envs[1], first, viewer},
		{envs[0], first, "outsider"}, {envs[0], "missing", viewer}, {envs[0], "latest", viewer},
	} {
		if w := request(tc.env, tc.id, tc.subject, valid, false); w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("cross-scope check returned %d", w.Code)
		}
	}
	if w := request(envs[0], other, viewer, `{"name":"Host"}`, false); w.Code != http.StatusNotFound {
		t.Fatalf("cross-scope host check returned %d", w.Code)
	}
	if err := storage.RevokeServiceToken(ctx, envs[0], token.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(envs[0], first, viewer, valid, true); w.Code != http.StatusNotFound {
		t.Fatalf("revoked service identity returned %d", w.Code)
	}
}
