package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestSimulatedSMSStatusAPIRequiresScopeAndRejectsConflicts(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "status-api.db"))
	oldOpen, oldLocal, oldPolicy, oldInsecure, oldDelay, oldKey := config.OpenWorkspace, config.LocalAuth, config.ScopedCallbackPolicyFile, config.AllowInsecureHTTP, config.TwilioCallbackDelay, config.TwilioAuthToken
	config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP, config.TwilioCallbackDelay, config.TwilioAuthToken = true, false, true, 0, ""
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth, config.ScopedCallbackPolicyFile, config.AllowInsecureHTTP, config.TwilioCallbackDelay, config.TwilioAuthToken = oldOpen, oldLocal, oldPolicy, oldInsecure, oldDelay, oldKey
	})
	setup()
	defer storage.Close()
	ctx := context.Background()
	id, err := storage.StoreTwilioSMS(ctx, storage.LegacyEnvironmentID, nil, "", false, storage.SMSMessage{From: "a", To: "b", Body: "private", AccountSID: "account"})
	if err != nil {
		t.Fatal(err)
	}
	viewer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	release, entered := make(chan struct{}), make(chan struct{}, 1)
	var once sync.Once
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			entered <- struct{}{}
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() { once.Do(func() { close(release) }); receiver.Close() }()
	target := receiver.URL + "/status"
	policy, err := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": storage.LegacyEnvironmentID, "url": target, "allowed_ips": []string{"127.0.0.1/32"}}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedCallbackPolicyFile = path
	router := apiRoutes()
	base := "/api/v1/environments/" + storage.LegacyEnvironmentID + "/sms/" + id
	request := func(method, path, payload string, actor context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(payload)).WithContext(actor)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "admin", Admin: true})
	viewerCtx := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role})
	data, err := json.Marshal(map[string]string{"account_id": "account", "callback_url": target, "scenario": "failed"})
	if err != nil {
		t.Fatal(err)
	}
	if got := request(http.MethodPost, base+"/simulate-status", string(data), viewerCtx); got.Code != http.StatusNotFound {
		t.Fatalf("viewer wrote: %d", got.Code)
	}
	for _, bad := range []string{`{"unexpected":true}`, `{"scenario":"failed","scenario":"sent"}`, `{"scenario":"one"} {"scenario":"two"}`} {
		if got := request(http.MethodPost, base+"/simulate-status", bad, actor); got.Code != http.StatusBadRequest {
			t.Fatalf("invalid request returned %d", got.Code)
		}
	}
	if got := request(http.MethodPost, base+"/simulate-status", strings.Replace(string(data), target, "http://127.0.0.1:1/unapproved", 1), actor); got.Code != http.StatusForbidden {
		t.Fatalf("unapproved URL returned %d", got.Code)
	}
	if got := request(http.MethodPost, strings.Replace(base, storage.LegacyEnvironmentID, "another-environment", 1)+"/simulate-status", string(data), actor); got.Code != http.StatusNotFound {
		t.Fatalf("wrong environment returned %d", got.Code)
	}
	got := request(http.MethodPost, base+"/simulate-status", string(data), actor)
	if got.Code != http.StatusAccepted || got.Header().Get("Cache-Control") != "no-store" || strings.Contains(got.Body.String(), target) || strings.Contains(got.Body.String(), "private") {
		t.Fatalf("accepted response: %d %s", got.Code, got.Body.String())
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("callback missing")
	}
	if got := request(http.MethodPost, base+"/simulate-status", string(data), actor); got.Code != http.StatusConflict {
		t.Fatalf("pending callback returned %d", got.Code)
	}
	once.Do(func() { close(release) })
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			report, e := storage.ReadSMSCallbackReport(ctx, storage.LegacyEnvironmentID, id)
			if e == nil && report != nil && report.State == storage.CallbackCompleted {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("callback did not finish")
	}
	wait()
	if got := request(http.MethodPost, base+"/simulate-status", string(data), actor); got.Code != http.StatusAccepted {
		t.Fatalf("second sequence: %d %s", got.Code, got.Body.String())
	}
	wait()
	got = request(http.MethodGet, base+"/callback", "", actor)
	var activity struct {
		State    string `json:"state"`
		Previous []struct {
			State string `json:"state"`
		} `json:"previous"`
	}
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &activity) != nil || activity.State != "completed" || len(activity.Previous) != 1 || activity.Previous[0].State != "completed" || strings.Contains(got.Body.String(), target) {
		t.Fatalf("activity response: %d %s", got.Code, got.Body.String())
	}
}
