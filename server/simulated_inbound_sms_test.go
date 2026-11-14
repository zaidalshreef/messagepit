package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestSimulatedInboundSMSAPIRequiresScopedWriteAccess(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "inbound-api.db"))
	oldOpen, oldLocal, oldPolicy := config.OpenWorkspace, config.LocalAuth, config.ScopedInboundSMSPolicyFile
	config.OpenWorkspace, config.LocalAuth = true, false
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth, config.ScopedInboundSMSPolicyFile = oldOpen, oldLocal, oldPolicy
	})
	setup()
	defer storage.Close()
	ctx := context.Background()
	events := make(chan string, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- r.FormValue("MessageSid")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	policy, err := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": storage.LegacyEnvironmentID, "url": target, "allowed_ips": []string{"127.0.0.1/32"}}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedInboundSMSPolicyFile = path
	viewer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	base := "/api/v1/environments/" + storage.LegacyEnvironmentID + "/sms/incoming"
	body, err := json.Marshal(map[string]any{"from": "+15550001111", "to": "+15550002222", "body": "Synthetic inbound", "account_id": "ACsynthetic", "callback_url": target, "media": []any{map[string]string{"url": "https://example.test/image?signature=synthetic", "content_type": "image/png"}}})
	if err != nil {
		t.Fatal(err)
	}
	request := func(payload string, actor context.Context) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, base, strings.NewReader(payload)).WithContext(actor)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	viewerCtx := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role})
	if w := request(string(body), viewerCtx); w.Code != http.StatusNotFound {
		t.Fatalf("viewer queued an incoming simulation: %d", w.Code)
	}
	group, err := storage.CreateGroup(ctx, "Different project")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Isolated environment")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment setup failed: %v", err)
	}
	otherToken, _, err := storage.IssueServiceToken(ctx, envs[0].ID, "other environment", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otherCtx := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: otherToken.ID, EnvironmentID: otherToken.EnvironmentID, Role: otherToken.Role})
	if w := request(string(body), otherCtx); w.Code != http.StatusNotFound {
		t.Fatalf("other environment queued an incoming simulation: %d", w.Code)
	}
	admin := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	if w := request(`{"unexpected":true}`, admin); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid incoming request returned %d", w.Code)
	}
	for _, invalid := range []string{`{"from":"first","from":"second"}`, `{"body":"\ud800"}`, `{"body":"one"} {"body":"two"}`, `{"media":[{"url":"https://example.test/a","url":"https://example.test/b","content_type":"image/png"}]}`} {
		if w := request(invalid, admin); w.Code != http.StatusBadRequest {
			t.Fatalf("ambiguous or malformed JSON returned %d", w.Code)
		}
	}
	if w := request(strings.Replace(string(body), target, "http://127.0.0.1:1/unapproved", 1), admin); w.Code != http.StatusForbidden {
		t.Fatalf("unapproved destination returned %d", w.Code)
	}
	config.ScopedInboundSMSPolicyFile = ""
	if w := request(string(body), admin); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled incoming simulation returned %d", w.Code)
	}
	config.ScopedInboundSMSPolicyFile = path
	w := request(string(body), admin)
	var result struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" || strings.Contains(w.Body.String(), target) || strings.Contains(w.Body.String(), "Synthetic inbound") || strings.Contains(w.Body.String(), "signature=synthetic") {
		t.Fatalf("accepted response was invalid: %d %s", w.Code, w.Body.String())
	}
	stored, err := storage.GetSMS(result.ID)
	if err != nil || len(stored.MediaURLs) != 1 || stored.MediaURLs[0] != "https://example.test/image?signature=synthetic" {
		t.Fatalf("scoped API did not capture the media reference: %v", err)
	}
	select {
	case id := <-events:
		if id != result.ID {
			t.Fatal("receiver saw a different message")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receiver did not get the simulated message")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		report, err := storage.ReadSMSCallbackReport(ctx, storage.LegacyEnvironmentID, result.ID)
		if err == nil && report != nil && report.State == storage.CallbackCompleted {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+storage.LegacyEnvironmentID+"/sms/"+result.ID+"/simulation", nil).WithContext(admin)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, r)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"received"`) {
				t.Fatalf("incoming simulation returned the wrong state: %d %s", response.Code, response.Body.String())
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("incoming callback did not finish")
}

func TestSimulatedInboundMediaLocalAccountPermissions(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "inbound-media-local.db"))
	oldOpen, oldLocal, oldPolicy, oldKey := config.OpenWorkspace, config.LocalAuth, config.ScopedInboundSMSPolicyFile, config.TwilioAuthToken
	config.OpenWorkspace, config.LocalAuth, config.TwilioAuthToken = false, true, ""
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth, config.ScopedInboundSMSPolicyFile, config.TwilioAuthToken = oldOpen, oldLocal, oldPolicy, oldKey
	})
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Incoming media group")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Incoming media project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("environment setup failed")
	}
	const username, password = "media-developer", "synthetic-password-123"
	if err := storage.CreateLocalUser(ctx, username, password); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, username, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Viewer); err != nil {
		t.Fatal(err)
	}
	received := make(chan string, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		received <- r.FormValue("MediaContentType0")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	policy, _ := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": envs[0].ID, "url": target, "allowed_ips": []string{"127.0.0.1/32"}}}})
	path := filepath.Join(t.TempDir(), "incoming-media-policy.json")
	if err := os.WriteFile(path, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedInboundSMSPolicyFile = path
	payload, _ := json.Marshal(map[string]any{"from": "sender", "to": "recipient", "account_id": "ACsynthetic", "callback_url": target, "media": []any{map[string]string{"url": "https://example.test/image", "content_type": "image/png"}}})
	actor := websession.WithPrincipal(ctx, principal)
	router := apiRoutes()
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+envs[0].ID+"/sms/incoming", strings.NewReader(string(payload))).WithContext(actor)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request(); w.Code != http.StatusNotFound {
		t.Fatalf("viewer could submit media simulation: %d", w.Code)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Developer); err != nil {
		t.Fatal(err)
	}
	w := request()
	var result struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" {
		t.Fatalf("developer media simulation failed: %d", w.Code)
	}
	select {
	case contentType := <-received:
		if contentType != "image/png" {
			t.Fatal("incorrect declared type")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("media event was not sent")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		report, err := storage.ReadSMSCallbackReport(ctx, envs[0].ID, result.ID)
		if err == nil && report != nil && report.State == storage.CallbackCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	report, err := storage.ReadSMSCallbackReport(ctx, envs[0].ID, result.ID)
	if err != nil || report == nil || report.State != storage.CallbackCompleted {
		t.Fatal("media callback did not finish")
	}
	detail := func(current context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+envs[0].ID+"/sms/"+result.ID, nil).WithContext(current)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := detail(actor); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"DeclaredMediaContentTypes":["image/png"]`) {
		t.Fatal("authorized SMS detail lost its declared type")
	}
	if err := storage.CreateLocalUser(ctx, "unrelated-user", "synthetic-password-456"); err != nil {
		t.Fatal(err)
	}
	other, err := storage.AuthenticateLocalUser(ctx, "unrelated-user", "synthetic-password-456")
	if err != nil {
		t.Fatal(err)
	}
	if w := detail(websession.WithPrincipal(ctx, other)); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "image/png") {
		t.Fatal("unrelated user read a media declaration")
	}
}
