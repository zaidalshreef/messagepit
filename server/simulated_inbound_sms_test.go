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
	body, err := json.Marshal(map[string]string{"from": "+15550001111", "to": "+15550002222", "body": "Synthetic inbound", "account_id": "ACsynthetic", "callback_url": target})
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
	admin := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	if w := request(`{"unexpected":true}`, admin); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid incoming request returned %d", w.Code)
	}
	for _, invalid := range []string{`{"from":"first","from":"second"}`, `{"body":"\ud800"}`, `{"body":"one"} {"body":"two"}`} {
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
	if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" || strings.Contains(w.Body.String(), target) || strings.Contains(w.Body.String(), "Synthetic inbound") {
		t.Fatalf("accepted response was invalid: %d %s", w.Code, w.Body.String())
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
