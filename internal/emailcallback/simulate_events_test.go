package emailcallback

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSimulatedEmailEventsRetryAndRollback(t *testing.T) {
	type delivery struct {
		event, id string
		body      string
	}
	events := make(chan delivery, 3)
	var attempts atomic.Int32
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var payload []map[string]any
		signature, sigErr := base64.StdEncoding.DecodeString(r.Header.Get("X-Twilio-Email-Event-Webhook-Signature"))
		digest := sha256.Sum256(append([]byte(r.Header.Get("X-Twilio-Email-Event-Webhook-Timestamp")), body...))
		if err != nil || sigErr != nil || !ecdsa.VerifyASN1(&key.PublicKey, digest[:], signature) ||
			json.Unmarshal(body, &payload) != nil || len(payload) != 1 || r.Header.Get("X-MIM-DevLab-Simulation") != "true" {
			t.Error("invalid simulated event or signature")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if payload[0]["email"] != "selected@example.test" || payload[0]["smtp-id"] != "<original@example.test>" ||
			payload[0]["category"] != "release" || payload[0]["tenant"] != "synthetic" || payload[0]["notification_id"] != "notice-1" ||
			strings.Contains(string(body), "private-body") || strings.Contains(string(body), "blind@example.test") {
			t.Error("event metadata or recipient privacy was incorrect")
		}
		events <- delivery{event: payload[0]["event"].(string), id: payload[0]["sg_event_id"].(string), body: string(body)}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	config.ScopedEmailCallbackPolicyFile = ""
	raw := []byte("From: sender@example.test\r\nTo: selected@example.test\r\nBcc: blind@example.test\r\nMessage-ID: <original@example.test>\r\nX-SMTPAPI: {\"category\":\"release\",\"unique_args\":{\"tenant\":\"synthetic\"}}\r\nX-Notification-Id: notice-1\r\n\r\nprivate-body")
	record, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	config.EmailWebhookSigningKey = "synthetic-key"
	config.SetEmailWebhookPrivateKey(key)
	actor := openIncomingActor()
	if _, err := SimulateEmailEvents(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "unknown"); !errors.Is(err, ErrEventSimulationInvalid) {
		t.Fatalf("unknown scenario accepted: %v", err)
	}
	if _, err := SimulateEmailEvents(actor, storage.LegacyEnvironmentID, record, fixture.server.URL+"/other", "selected@example.test", "bounce"); !errors.Is(err, ErrEventSimulationDenied) {
		t.Fatalf("unapproved target accepted: %v", err)
	}
	if _, err := fixture.db.Exec(`CREATE TRIGGER reject_manual_event BEFORE INSERT ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := SimulateEmailEvents(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "bounce"); err == nil {
		t.Fatal("injected queue failure was ignored")
	}
	var reports int
	if err := fixture.db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports WHERE RecordID = ?`, record).Scan(&reports); err != nil || reports != 0 {
		t.Fatalf("queue failure left an activity record: %d %v", reports, err)
	}
	if _, err := fixture.db.Exec(`DROP TRIGGER reject_manual_event`); err != nil {
		t.Fatal(err)
	}
	if id, err := SimulateEmailEvents(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "bounce"); err != nil || id == "" {
		t.Fatalf("simulation did not recover: %v", err)
	}
	Start()
	var received []delivery
	for range 3 {
		select {
		case event := <-events:
			received = append(received, event)
		case <-time.After(8 * time.Second):
			t.Fatal("event sequence did not finish")
		}
	}
	if received[0].event != "processed" || received[1].event != "processed" || received[2].event != "bounce" ||
		received[0].id == "" || received[0].id != received[1].id || received[0].body != received[1].body || received[2].id == received[0].id {
		t.Fatal("retry did not preserve event identity or ordering")
	}
	fixture.waitState(t, record, "completed")
	activity, err := storage.ReadEmailCallbackActivity(actor, storage.LegacyEnvironmentID, record)
	encoded, _ := json.Marshal(activity)
	if err != nil || activity.Total != 1 || activity.Completed != 1 || len(activity.Recent) != 3 ||
		strings.Contains(string(encoded), "selected@example.test") || strings.Contains(string(encoded), fixture.server.URL) {
		t.Fatal("activity was missing or exposed a recipient or destination")
	}
}

func TestSimulatedEmailEventsStopWhenApprovalIsWithdrawn(t *testing.T) {
	var attempts atomic.Int32
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	config.ScopedEmailCallbackPolicyFile = ""
	record := fixture.capture(t)
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	if _, err := SimulateEmailEvents(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test", "delivered"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture.policy, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	Start()
	fixture.waitState(t, record, "stopped")
	if attempts.Load() != 0 {
		t.Fatal("event was sent after destination approval was withdrawn")
	}
}

func TestSimulatedEmailEventsRejectOversizedMetadata(t *testing.T) {
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	config.ScopedEmailCallbackPolicyFile = ""
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nX-SMTPAPI: {\"unique_args\":{\"large\":\"" + strings.Repeat("x", 70000) + "\"}}\r\n\r\nSynthetic")
	record, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	actor := openIncomingActor()
	if _, err := SimulateEmailEvents(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test", "delivered"); !errors.Is(err, storage.ErrEmailCallbackTooLarge) {
		t.Fatalf("oversized event metadata returned %v", err)
	}
	activity, err := storage.ReadEmailCallbackActivity(actor, storage.LegacyEnvironmentID, record)
	if err != nil || activity.Total != 0 {
		t.Fatal("oversized event created activity")
	}
	config.ScopedEmailCallbackPolicyFile = ""
	ordinary := fixture.capture(t)
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	if _, err := SimulateEmailEvents(actor, storage.LegacyEnvironmentID, ordinary, fixture.server.URL, "receiver@example.test", "delivered"); err != nil {
		t.Fatalf("simulation did not recover after oversized input: %v", err)
	}
}

func TestSimulatedEmailEventsResumeAfterDatabaseRestart(t *testing.T) {
	events := make(chan string, 2)
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []struct {
			Event string `json:"event"`
		}
		if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload) != 1 {
			t.Error("invalid resumed event")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- payload[0].Event
		w.WriteHeader(http.StatusNoContent)
	}))
	config.ScopedEmailCallbackPolicyFile = ""
	record := fixture.capture(t)
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	if _, err := SimulateEmailEvents(openIncomingActor(), storage.LegacyEnvironmentID, record, fixture.server.URL, "receiver@example.test", "bounce"); err != nil {
		t.Fatal(err)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	Start()
	for _, want := range []string{"processed", "bounce"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("resumed event = %q, want %q", got, want)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("queued event did not resume after database restart")
		}
	}
	fixture.waitState(t, record, "completed")
}
