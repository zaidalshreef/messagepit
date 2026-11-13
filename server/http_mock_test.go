package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestProjectHTTPMockWorkflow(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "http-mock.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic mocks")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("could not create synthetic environment")
		}
		environments = append(environments, envs[0].ID)
	}
	issue := func(env string, role access.Role) (storage.ServiceToken, string) {
		t.Helper()
		token, secret, err := storage.IssueServiceToken(ctx, env, "synthetic", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token, secret
	}
	writer, writerSecret := issue(environments[0], access.Developer)
	viewer, _ := issue(environments[0], access.Viewer)
	other, otherSecret := issue(environments[1], access.Developer)
	router := apiRoutes()
	api := func(method, env, suffix, body string, token storage.ServiceToken) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "/api/v1/environments/"+env+"/mock-rules"+suffix, strings.NewReader(body))
		principal := websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
		request = request.WithContext(websession.WithServicePrincipal(request.Context(), principal))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	invoke := func(method, path, secret string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(`{"item":"synthetic"}`))
		request.RemoteAddr = "127.0.0.1:1234"
		request.Header.Set("Authorization", "Bearer "+secret)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		webhookd.CaptureHandler(response, request)
		return response
	}
	input := `{"method":"POST","path":"/api/inventory","status":503,"content_type":"application/json","body":"{\"error\":\"synthetic outage\"}"}`
	if w := api(http.MethodPost, environments[0], "", input, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer changed mock rules: %d", w.Code)
	}
	w := api(http.MethodPost, environments[0], "", input, writer)
	var created struct {
		Rule struct {
			ID string `json:"id"`
		} `json:"rule"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.Rule.ID == "" {
		t.Fatalf("create mock returned %d: %s", w.Code, w.Body.String())
	}
	if w := api(http.MethodPost, environments[0], "", input, writer); w.Code != http.StatusConflict {
		t.Fatalf("duplicate method/path returned %d", w.Code)
	}
	if w := api(http.MethodGet, environments[0], "", "", viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), created.Rule.ID) {
		t.Fatal("viewer could not inspect its environment's mock")
	}
	if w := api(http.MethodGet, environments[0], "", "", other); w.Code != http.StatusNotFound {
		t.Fatal("another environment read mock rules")
	}
	if w := api(http.MethodDelete, environments[1], "/"+created.Rule.ID, "", other); w.Code != http.StatusNotFound {
		t.Fatal("another environment deleted a mock")
	}
	for _, invalid := range []string{
		`{"method":"CONNECT","path":"/api","status":200,"content_type":"text/plain","body":"x"}`,
		`{"method":"GET","path":"https://example.test","status":200,"content_type":"text/plain","body":"x"}`,
		`{"method":"GET","path":"/api?x=1","status":200,"content_type":"text/plain","body":"x"}`,
		`{"method":"GET","path":"/api","status":204,"content_type":"text/plain","body":"not empty"}`,
		`{"method":"GET","path":"/api","status":200,"content_type":"text/plain\r\nX-Injected: yes","body":"x"}`,
		`{"method":"GET","path":"/api","status":200,"content_type":"text/plain","body":"` + strings.Repeat("x", 4097) + `"}`,
		`{"method":"GET","path":"/api","status":200,"content_type":"text/plain; x=\"` + strings.Repeat("é", 90) + `\"","body":"x"}`,
		`{"method":"GET","METHOD":"POST","path":"/api","status":200,"content_type":"text/plain","body":"x"}`,
		`{"method":"GET","path":"/api","status":200,"content_type":"text/plain","body":"` + string([]byte{0xff}) + `"}`,
		`{"method":"GET","path":"/api","status":200,"content_type":"text/plain","body":"\ud800"}`,
	} {
		if w := api(http.MethodPost, environments[0], "", invalid, writer); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid rule returned %d", w.Code)
		}
	}
	if w := invoke(http.MethodPost, "/api/inventory?request=one", otherSecret); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Mock") != "" {
		t.Fatal("another environment received the mock response")
	}
	w = invoke(http.MethodPost, "/api/inventory?request=one", writerSecret)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("X-MIM-DevLab-Mock") != "matched" || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != `{"error":"synthetic outage"}` {
		t.Fatalf("matched mock returned %d %q", w.Code, w.Body.String())
	}
	if captures, err := storage.ListEnvironmentWebhooks(environments[0], 0, 10); err != nil || len(captures) != 1 || captures[0].Path != "/api/inventory" {
		t.Fatal("matched request was not captured in its environment")
	}
	if w := invoke(http.MethodGet, "/api/inventory", writerSecret); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Mock") != "" {
		t.Fatal("unmatched method changed existing capture behavior")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_mock_capture BEFORE INSERT ON webhook_requests BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusInternalServerError || w.Header().Get("X-MIM-DevLab-Mock") != "" {
		t.Fatal("failed capture returned the mock response")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_mock_capture`); err != nil {
		t.Fatal(err)
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusServiceUnavailable {
		t.Fatal("capture did not recover after storage failure")
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusServiceUnavailable {
		t.Fatal("mock did not survive a database restart")
	}
	if _, err := db.Exec(`UPDATE http_mock_rules SET ContentType = ? WHERE ID = ?`, "text/plain\r\nX-Injected: yes", created.Rule.ID); err != nil {
		t.Fatal(err)
	}
	if w := api(http.MethodGet, environments[0], "", "", viewer); w.Code != http.StatusInternalServerError {
		t.Fatal("invalid stored mock was exposed")
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusInternalServerError || w.Header().Get("X-MIM-DevLab-Mock") != "" {
		t.Fatal("invalid stored mock was served")
	}
	if _, err := db.Exec(`UPDATE http_mock_rules SET ContentType = ? WHERE ID = ?`, "application/json", created.Rule.ID); err != nil {
		t.Fatal(err)
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusServiceUnavailable {
		t.Fatal("mock did not recover after the invalid stored value was repaired")
	}
	if _, err := db.Exec(`CREATE TRIGGER revoke_during_mock_delete AFTER DELETE ON http_mock_rules BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
		t.Fatal(err)
	}
	if w := api(http.MethodDelete, environments[0], "/"+created.Rule.ID, "", writer); w.Code != http.StatusNotFound {
		t.Fatal("delete succeeded after its credential was revoked during the transaction")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_during_mock_delete`); err != nil {
		t.Fatal(err)
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusServiceUnavailable {
		t.Fatal("failed delete did not roll back both the rule and credential change")
	}
	if w := api(http.MethodDelete, environments[0], "/"+created.Rule.ID, "", writer); w.Code != http.StatusNoContent {
		t.Fatalf("delete mock returned %d", w.Code)
	}
	if w := invoke(http.MethodPost, "/api/inventory", writerSecret); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Mock") != "" {
		t.Fatal("deleted mock continued to match")
	}
	w = api(http.MethodPost, environments[0], "", `{"method":"GET","path":"/unicode","status":200,"content_type":"text/plain; charset=utf-8","body":"\ud83d\ude00"}`, writer)
	if w.Code != http.StatusCreated {
		t.Fatalf("valid Unicode rule returned %d", w.Code)
	}
	if w := invoke(http.MethodGet, "/unicode", writerSecret); w.Code != http.StatusOK || w.Body.String() != "😀" || w.Header().Get("X-MIM-DevLab-Mock") != "matched" {
		t.Fatal("valid Unicode response did not round-trip")
	}
}

func TestHTTPMockWriteRechecksAccessAfterBodyRead(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldWAL := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = oldDB, oldTenant, oldLocal, oldOpen, oldWAL
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mock-inflight.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = "", true, false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Mock permission changes")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("missing test environment")
	}
	env := envs[0].ID
	otherDB, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer otherDB.Close()
	router := apiRoutes()
	for _, scenario := range []string{"role revoked", "account disabled", "password reset", "token revoked", "token expired", "token downgraded", "active user", "active token"} {
		t.Run(scenario, func(t *testing.T) {
			user := strings.ReplaceAll(scenario, " ", "-")
			if err := storage.CreateLocalUser(ctx, user, "synthetic-test-password"); err != nil {
				t.Fatal(err)
			}
			principal, err := storage.AuthenticateLocalUser(ctx, user, "synthetic-test-password")
			if err != nil {
				t.Fatal(err)
			}
			if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
				t.Fatal(err)
			}
			if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Developer); err != nil {
				t.Fatal(err)
			}
			token, _, err := storage.IssueServiceToken(ctx, env, "synthetic", access.Developer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			before, err := storage.ListHTTPMockRules(ctx, env)
			if err != nil {
				t.Fatal(err)
			}
			body := &pausedCaptureBody{reader: strings.NewReader(`{"method":"POST","path":"/` + user + `","status":200,"content_type":"text/plain","body":"ok"}`), entered: make(chan struct{}), release: make(chan struct{})}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/mock-rules", body)
			if strings.Contains(scenario, "token") {
				req = req.WithContext(websession.WithServicePrincipal(req.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role}))
			} else {
				req = req.WithContext(websession.WithPrincipal(req.Context(), principal))
			}
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { w := httptest.NewRecorder(); router.ServeHTTP(w, req); result <- w }()
			select {
			case <-body.entered:
			case <-time.After(5 * time.Second):
				close(body.release)
				t.Fatal("request did not reach body read")
			}
			switch scenario {
			case "role revoked":
				err = storage.RevokeProjectRole(ctx, project.ID, principal.Issuer, principal.Subject)
			case "account disabled":
				err = storage.DisableLocalUser(ctx, user)
			case "password reset":
				err = storage.ResetLocalPassword(ctx, user, "synthetic-replacement-password")
			case "token revoked":
				err = storage.RevokeServiceToken(ctx, env, token.ID)
			case "token expired":
				_, err = otherDB.ExecContext(ctx, `UPDATE service_tokens SET Expires = 0 WHERE ID = ?`, token.ID)
			case "token downgraded":
				_, err = otherDB.ExecContext(ctx, `UPDATE service_tokens SET Role = ? WHERE ID = ?`, string(access.Viewer), token.ID)
			}
			close(body.release)
			if err != nil {
				t.Fatal(err)
			}
			var w *httptest.ResponseRecorder
			select {
			case w = <-result:
			case <-time.After(5 * time.Second):
				t.Fatal("request did not finish")
			}
			want, increment := http.StatusNotFound, 0
			if strings.HasPrefix(scenario, "active") {
				want, increment = http.StatusCreated, 1
			}
			if w.Code != want {
				t.Fatalf("status = %d, want %d", w.Code, want)
			}
			after, err := storage.ListHTTPMockRules(ctx, env)
			if err != nil || len(after) != len(before)+increment {
				t.Fatalf("unauthorized write or missing rule: count=%d error=%v", len(after), err)
			}
		})
	}
}

func TestOpenWorkspaceHTTPMockAndPreflight(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "open-mock.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", false, true
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Open mocks")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("missing test environment")
	}
	env := envs[0].ID
	router := apiRoutes()
	body := `{"method":"HEAD","path":"/head","status":202,"content_type":"text/plain","body":"not sent for HEAD"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/mock-rules", strings.NewReader(body))
	req = req.WithContext(websession.WithPrincipal(req.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("open mock creation = %d: %s", w.Code, w.Body.String())
	}
	head := httptest.NewRequest(http.MethodHead, "/head", nil)
	head.Header.Set("X-DevLab-Environment", env)
	w = httptest.NewRecorder()
	webhookd.CaptureHandler(w, head)
	if w.Code != http.StatusAccepted || w.Body.Len() != 0 || w.Header().Get("X-MIM-DevLab-Mock") != "matched" {
		t.Fatalf("HEAD response = %d, body %q", w.Code, w.Body.String())
	}
	preflight := httptest.NewRequest(http.MethodOptions, "/head", nil)
	preflight.Header.Set("Origin", "https://example.test")
	preflight.Header.Set("Access-Control-Request-Method", "HEAD")
	w = httptest.NewRecorder()
	webhookd.CaptureHandler(w, preflight)
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight response = %d", w.Code)
	}
	captures, err := storage.ListEnvironmentWebhooks(env, 0, 10)
	if err != nil || len(captures) != 1 {
		t.Fatalf("preflight was captured or HEAD was missed: %d, %v", len(captures), err)
	}
	openCtx := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
	for i := 0; i < 99; i++ {
		_, err := storage.CreateHTTPMockRule(openCtx, env, storage.HTTPMockRule{Method: "GET", Path: fmt.Sprintf("/synthetic-%d", i), Status: 200, ContentType: "text/plain"})
		if err != nil {
			t.Fatalf("create rule %d: %v", i, err)
		}
	}
	_, err = storage.CreateHTTPMockRule(openCtx, env, storage.HTTPMockRule{Method: "GET", Path: "/over-limit", Status: 200, ContentType: "text/plain"})
	if err != storage.ErrHTTPMockConflict {
		t.Fatalf("expected rule limit conflict, got %v", err)
	}
	rules, err := storage.ListHTTPMockRules(ctx, env)
	if err != nil || len(rules) != 100 {
		t.Fatalf("rule limit did not preserve 100 rules: %d, %v", len(rules), err)
	}
}
