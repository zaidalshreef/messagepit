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
	"github.com/coreydaley/messagepit/internal/emailcallback"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestSimulatedEmailEventsAPI(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldOpen, oldLocal, oldPolicy, oldMax := config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile, config.MaxMessages
	oldSigning, oldKey, oldDelay := config.EmailWebhookSigningKey, config.EmailWebhookPrivateKey(), config.EmailWebhookEventDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile, config.MaxMessages = oldOpen, oldLocal, oldPolicy, oldMax
		config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = oldSigning, oldDelay
		config.SetEmailWebhookPrivateKey(oldKey)
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "event-simulation.db"))
	config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile = "", "/", true, false, ""
	config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = "", 0
	config.SetEmailWebhookPrivateKey(nil)
	setup()
	defer storage.Close()
	ctx := context.Background()
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nMessage-ID: <fixture@example.test>\r\n\r\nPrivate content")
	record, err := storage.StoreInEnvironment(ctx, storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	type eventPayload struct {
		Event string `json:"event"`
		Email string `json:"email"`
		URL   string `json:"url"`
	}
	events := make(chan eventPayload, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []eventPayload
		if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload) != 1 || payload[0].Email != "receiver@example.test" || r.Header.Get("X-MIM-DevLab-Simulation") != "true" {
			t.Error("invalid simulated email event")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- payload[0]
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	policy, _ := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": storage.LegacyEnvironmentID, "url": receiver.URL, "allowed_ips": []string{"127.0.0.1/32"}}}})
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policyPath, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = policyPath
	viewer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	writer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "developer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Other group")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Other project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("other environment missing")
	}
	open := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	service := func(token storage.ServiceToken) context.Context {
		return websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	}
	path := "/api/v1/environments/" + storage.LegacyEnvironmentID + "/messages/" + record + "/simulate-events"
	body, _ := json.Marshal(map[string]string{"recipient": "receiver@example.test", "callback_url": receiver.URL, "scenario": "bounce"})
	router := apiRoutes()
	request := func(path, payload string, actor context.Context) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload)).WithContext(actor)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request(path, string(body), service(viewer)); w.Code != http.StatusNotFound {
		t.Fatalf("viewer queued event: %d", w.Code)
	}
	other := strings.Replace(path, storage.LegacyEnvironmentID, environments[0].ID, 1)
	if w := request(other, string(body), open); w.Code != http.StatusNotFound {
		t.Fatalf("other environment accessed capture: %d", w.Code)
	}
	for _, invalid := range []string{
		`{"recipient":"x","recipient":"y"}`, `{"unexpected":true}`, `{}`, string(body) + ` {}`,
		strings.Replace(string(body), `"bounce"`, `"unknown"`, 1), strings.Repeat("x", (32<<10)+1),
	} {
		if w := request(path, invalid, open); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid event request returned %d", w.Code)
		}
	}
	if w := request(path, strings.Replace(string(body), receiver.URL, receiver.URL+"/other", 1), open); w.Code != http.StatusForbidden {
		t.Fatalf("unapproved receiver returned %d", w.Code)
	}
	config.ScopedEmailCallbackPolicyFile = ""
	if w := request(path, string(body), open); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing policy returned %d", w.Code)
	}
	config.ScopedEmailCallbackPolicyFile = policyPath
	if err := storage.RevokeServiceToken(ctx, storage.LegacyEnvironmentID, writer.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(path, string(body), service(writer)); w.Code != http.StatusNotFound {
		t.Fatalf("revoked developer queued event: %d", w.Code)
	}
	activity, err := storage.ReadEmailCallbackActivity(ctx, storage.LegacyEnvironmentID, record)
	if err != nil || activity.Total != 0 {
		t.Fatal("rejected requests created callback activity")
	}
	w := request(path, string(body), open)
	var result struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" || strings.Contains(w.Body.String(), "receiver@example.test") {
		t.Fatalf("event simulation returned %d: %s", w.Code, w.Body.String())
	}
	emailcallback.Start()
	for _, want := range []string{"processed", "bounce"} {
		select {
		case got := <-events:
			if got.Event != want {
				t.Fatalf("event = %q, want %q", got.Event, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("simulated event was not delivered")
		}
	}
	click, _ := json.Marshal(map[string]string{"recipient": "receiver@example.test", "callback_url": receiver.URL, "scenario": "click", "link_url": "https://example.test/reset?synthetic=1"})
	if w := request(path, string(click), open); w.Code != http.StatusAccepted {
		t.Fatalf("click simulation returned %d", w.Code)
	}
	for _, want := range []string{"processed", "delivered", "open", "click"} {
		select {
		case got := <-events:
			if got.Event != want || want == "click" && got.URL != "https://example.test/reset?synthetic=1" {
				t.Fatalf("unexpected click sequence event: %#v", got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("click event was not delivered")
		}
	}
}
