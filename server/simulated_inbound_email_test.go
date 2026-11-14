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

func TestSimulatedIncomingEmailAPIRequiresScopedWriteAccess(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "incoming-email-api.db"))
	oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
	oldInbound, oldEvents := config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile
	config.OpenWorkspace, config.LocalAuth = true, false
	config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = "", ""
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal
		config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = oldInbound, oldEvents
	})
	setup()
	defer storage.Close()
	ctx := context.Background()
	events := make(chan string, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ MessageID string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Header.Get("X-MIM-DevLab-Simulation") != "true" {
			t.Error("incoming email webhook was invalid")
		}
		events <- payload.MessageID
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	policy, err := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": storage.LegacyEnvironmentID, "url": target, "allowed_ips": []string{"127.0.0.1/32"}}}})
	if err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policyPath, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedInboundEmailPolicyFile = policyPath
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nPrivate body")
	record, err := storage.StoreInEnvironment(ctx, storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	viewer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	admin := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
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
	router := apiRoutes()
	base := "/api/v1/environments/" + storage.LegacyEnvironmentID + "/messages/" + record + "/incoming"
	body, err := json.Marshal(map[string]string{"recipient": "receiver@example.test", "callback_url": target})
	if err != nil {
		t.Fatal(err)
	}
	request := func(path, payload string, actor context.Context) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload)).WithContext(actor)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	viewerCtx := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role})
	if w := request(base, string(body), viewerCtx); w.Code != http.StatusNotFound {
		t.Fatalf("viewer queued incoming email: %d", w.Code)
	}
	other := "/api/v1/environments/" + environments[0].ID + "/messages/" + record + "/incoming"
	if w := request(other, string(body), admin); w.Code != http.StatusNotFound {
		t.Fatalf("another environment accessed the capture: %d", w.Code)
	}
	if w := request(strings.Replace(base, record, "latest", 1), string(body), admin); w.Code != http.StatusNotFound {
		t.Fatalf("instance-wide latest alias was accepted: %d", w.Code)
	}
	for _, invalid := range []string{`{"unexpected":true}`, `{"recipient":"one","recipient":"two"}`, `{"recipient":"\ud800"}`, `{} {}`, `{"recipient":"bad","callback_url":"` + target + `"}`} {
		if w := request(base, invalid, admin); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid request returned %d", w.Code)
		}
	}
	if w := request(base, strings.Repeat("x", 5000), admin); w.Code != http.StatusBadRequest {
		t.Fatalf("oversized request returned %d", w.Code)
	}
	if w := request(base, strings.Replace(string(body), target, "http://127.0.0.1:1/unapproved", 1), admin); w.Code != http.StatusForbidden {
		t.Fatalf("unapproved destination returned %d", w.Code)
	}
	config.ScopedInboundEmailPolicyFile = ""
	if w := request(base, string(body), admin); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled incoming simulation returned %d", w.Code)
	}
	config.ScopedInboundEmailPolicyFile = policyPath
	w := request(base, string(body), admin)
	var result struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" || strings.Contains(w.Body.String(), target) || strings.Contains(w.Body.String(), "Private body") {
		t.Fatalf("accepted response was invalid: %d %s", w.Code, w.Body.String())
	}
	emailcallback.Start()
	select {
	case id := <-events:
		if id != result.ID {
			t.Fatal("receiver saw a different incoming event")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receiver did not get the simulated email")
	}
}
