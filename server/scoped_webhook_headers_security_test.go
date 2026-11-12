package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestExistingWebhookCredentialHeadersAreNotExposedInWorkspace(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "old-headers.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, true
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Historical webhooks")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Visible")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://identity.example.test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("synthetic project has no environment")
	}
	headers := map[string][]string{
		"cOOkIE":              {"session=synthetic-cookie-marker"},
		"AUTHORIZATION":       {"synthetic-auth-marker"},
		"pRoXy-AuThOrIzAtIoN": {"synthetic-proxy-marker"},
		"X-Allowed-Trace":     {"synthetic-trace-marker"},
		"X-Allowed-Special":   {`term_100%\حالة`},
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/historical", "", headers, []byte("synthetic body"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: viewer}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	base := "/api/v1/environments/" + envs[0].ID + "/webhooks"
	for _, path := range []string{base + "/" + id, "/api/v1/webhook/" + id} {
		w := request(path)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "synthetic-trace-marker") {
			t.Fatalf("historical detail returned HTTP %d or omitted an allowed header", w.Code)
		}
		for _, marker := range []string{"synthetic-cookie-marker", "synthetic-auth-marker", "synthetic-proxy-marker"} {
			if strings.Contains(w.Body.String(), marker) {
				t.Fatal("historical detail exposed a credential header")
			}
		}
	}
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"synthetic-cookie-marker", 0}, {"synthetic-auth-marker", 0}, {"synthetic-proxy-marker", 0},
		{"cOOkIE", 0}, {"synthetic-trace-marker", 1}, {"X-Allowed-Trace", 1},
		{`term_100%\حالة`, 1},
	} {
		w := request(base + "?query=" + url.QueryEscape(tc.query))
		var result struct {
			Total    int                   `json:"total"`
			Messages []struct{ ID string } `json:"messages"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Total != tc.want || len(result.Messages) != tc.want || tc.want == 1 && result.Messages[0].ID != id {
			t.Errorf("scoped header search %q returned HTTP %d or an incorrect count", tc.query, w.Code)
		}
	}
	stored, err := storage.GetWebhook(id)
	if err != nil || http.Header(stored.Headers).Get("X-Allowed-Trace") == "" || len(stored.Headers["cOOkIE"]) != 1 || stored.Headers["cOOkIE"][0] != "session=synthetic-cookie-marker" {
		t.Fatal("read-time redaction changed the stored historical capture")
	}
	config.OpenWorkspace = false
	legacy := request("/api/v1/webhook/" + id)
	if legacy.Code != http.StatusOK || !strings.Contains(legacy.Body.String(), "synthetic-cookie-marker") {
		t.Fatal("standalone legacy header behavior changed")
	}
	config.OpenWorkspace = true
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, "synthetic-invalid-header-json", id); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{base + "/" + id, base + "?query=not-present"} {
		w := request(path)
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "synthetic-invalid-header-json") || strings.Contains(w.Body.String(), "synthetic body") {
			t.Errorf("malformed headers returned partial data or exposed stored content: HTTP %d", w.Code)
		}
	}
}
