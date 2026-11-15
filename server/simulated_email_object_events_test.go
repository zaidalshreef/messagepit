package server

import (
	"context"
	"encoding/json"
	"io"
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

type emailEventReadHook struct {
	reader io.Reader
	once   func()
}

func (body *emailEventReadHook) Read(p []byte) (int, error) {
	if body.once != nil {
		body.once()
		body.once = nil
	}
	return body.reader.Read(p)
}

func TestSimulatedEmailObjectEventsAPI(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldOpen, oldLocal, oldPolicy, oldMax := config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile, config.MaxMessages
	oldSigning, oldKey, oldDelay := config.EmailWebhookSigningKey, config.EmailWebhookPrivateKey(), config.EmailWebhookEventDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile, config.MaxMessages = oldOpen, oldLocal, oldPolicy, oldMax
		config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = oldSigning, oldDelay
		config.SetEmailWebhookPrivateKey(oldKey)
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "object-event.db"))
	config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile = "", "/", true, false, ""
	config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = "", 0
	config.SetEmailWebhookPrivateKey(nil)
	setup()
	defer storage.Close()
	ctx := context.Background()
	const clientID = "883953f4-6105-42a2-a16a-77a8eac79483"
	raw := []byte("From: sender@example.test\r\nTo: original@example.test\r\nMessage-ID: <" + clientID + "@devlab.invalid>\r\nSubject: Synthetic event\r\n\r\nPrivate body")
	username := "postmark"
	record, err := storage.StoreEmailCaptureInEnvironment(ctx, storage.LegacyEnvironmentID, storage.EmailCapture{
		Body: raw, Tags: []string{"fixture"}, CaptureMetadata: map[string]string{"flow": "test"},
	}, &username)
	if err != nil {
		t.Fatal(err)
	}
	type received struct {
		data   map[string]any
		header http.Header
	}
	events := make(chan received, 2)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event map[string]any
		if json.NewDecoder(r.Body).Decode(&event) != nil {
			t.Error("expected one JSON object")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- received{data: event, header: r.Header.Clone()}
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
	open := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	viewerCtx := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role})
	path := "/api/v1/environments/" + storage.LegacyEnvironmentID + "/messages/" + record + "/simulate-events"
	router := apiRoutes()
	request := func(scenario, format string, actor context.Context) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"recipient": "recipient@example.test", "callback_url": receiver.URL, "scenario": scenario, "event_format": format})
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body))).WithContext(actor)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request("delivered", "object", viewerCtx); w.Code != http.StatusNotFound {
		t.Fatalf("viewer queued event: %d", w.Code)
	}
	writer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	writerCtx := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: writer.ID, EnvironmentID: writer.EnvironmentID, Role: writer.Role})
	body := &emailEventReadHook{reader: strings.NewReader(`{"invalid":`), once: func() {
		if err := storage.RevokeServiceToken(ctx, storage.LegacyEnvironmentID, writer.ID); err != nil {
			t.Error(err)
		}
	}}
	r := httptest.NewRequest(http.MethodPost, path, body).WithContext(writerCtx)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("request with writer revoked during body read returned %d", w.Code)
	}
	for _, invalid := range [][2]string{{"open", "object"}, {"delivered", "unknown"}} {
		if w := request(invalid[0], invalid[1], open); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid format/scenario returned %d", w.Code)
		}
	}
	prefix := `{"recipient":"recipient@example.test","callback_url":"` + receiver.URL + `","scenario":"delivered",`
	for _, suffix := range []string{
		`"event_format":null}`,
		`"event_format":""}`,
		`"event_format":"object","EVENT_FORMAT":"array"}`,
		`"RECIPIENT":"other@example.test"}`,
	} {
		payload := prefix + suffix
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload)).WithContext(open)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("ambiguous or null request returned %d", w.Code)
		}
	}
	activity, err := storage.ReadEmailCallbackActivity(ctx, storage.LegacyEnvironmentID, record)
	if err != nil || activity.Total != 0 {
		t.Fatal("invalid requests created callback activity")
	}
	for _, scenario := range []string{"delivered", "bounce"} {
		w := request(scenario, "object", open)
		var result struct {
			ID string `json:"id"`
		}
		if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" {
			t.Fatalf("object event returned %d: %s", w.Code, w.Body.String())
		}
	}
	emailcallback.Start()
	seen := map[string]bool{}
	for range 2 {
		select {
		case event := <-events:
			name, _ := event.data["RecordType"].(string)
			seen[name] = true
			if event.data["MessageID"] != clientID || event.data["Tag"] != "fixture" || event.header.Get("X-MIM-DevLab-Simulation") != "true" || event.header.Get("X-Twilio-Email-Event-Webhook-Signature") != "" {
				t.Fatalf("unexpected object event: %#v", event.data)
			}
			if metadata, ok := event.data["Metadata"].(map[string]any); !ok || metadata["flow"] != "test" {
				t.Fatal("captured application metadata was not included")
			}
			encoded, _ := json.Marshal(event.data)
			if strings.Contains(string(encoded), "Private body") || strings.Contains(string(encoded), "original@example.test") {
				t.Fatal("object event exposed message body or unrelated recipient")
			}
		case <-time.After(8 * time.Second):
			t.Fatal("object event was not delivered to the approved local receiver")
		}
	}
	if !seen["Delivery"] || !seen["Bounce"] {
		t.Fatalf("missing requested event types: %#v", seen)
	}
}
