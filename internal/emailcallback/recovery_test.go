package emailcallback

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

type callbackFixture struct {
	server *httptest.Server
	policy string
	db     *sql.DB
}

func newCallbackFixture(t *testing.T, handler http.Handler) callbackFixture {
	t.Helper()
	oldDB, oldTenant, oldOpen, oldLocal, oldPolicy := config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile
	oldSigning, oldKey, oldDelay := config.EmailWebhookSigningKey, config.EmailWebhookPrivateKey(), config.EmailWebhookEventDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile = oldDB, oldTenant, oldOpen, oldLocal, oldPolicy
		config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = oldSigning, oldDelay
		config.SetEmailWebhookPrivateKey(oldKey)
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth = filepath.Join(t.TempDir(), "email-events.db"), "", true, false
	config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = "", 0
	config.SetEmailWebhookPrivateKey(nil)
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	path := filepath.Join(t.TempDir(), "policy.json")
	policy, _ := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": storage.LegacyEnvironmentID, "url": server.URL, "allowed_ips": []string{"127.0.0.1/32"}}}})
	if err := os.WriteFile(path, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return callbackFixture{server: server, policy: path, db: database}
}

func (f callbackFixture) capture(t *testing.T) string {
	t.Helper()
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nPrivate body")
	id, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &body, nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f callbackFixture) waitState(t *testing.T, id, want string) string {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		var state, attempts string
		if err := f.db.QueryRow(`SELECT State, Attempts FROM email_callback_reports WHERE RecordID = ?`, id).Scan(&state, &attempts); err == nil && state == want {
			return attempts
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("callback did not reach state %s", want)
	return ""
}

func TestEmailCallbackRetriesWithStableEventIdentity(t *testing.T) {
	type received struct{ event, id string }
	events := make(chan received, 4)
	var count atomic.Int32
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload []struct {
			Event string `json:"event"`
			ID    string `json:"sg_event_id"`
		}
		if json.Unmarshal(body, &payload) != nil || len(payload) != 1 || r.Header.Get("X-Twilio-Email-Event-Webhook-Signature") != "" {
			t.Error("unsigned callback did not contain one event")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- received{payload[0].Event, payload[0].ID}
		if count.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	id := fixture.capture(t)
	Start()
	got := make([]received, 0, 3)
	for range 3 {
		select {
		case item := <-events:
			got = append(got, item)
		case <-time.After(5 * time.Second):
			t.Fatal("callback retry did not finish")
		}
	}
	if got[0].event != "processed" || got[1].event != "processed" || got[2].event != "delivered" || got[0].id == "" || got[0].id != got[1].id || got[1].id == got[2].id {
		t.Fatal("retry changed the event identity or order")
	}
	var attempts []storage.EmailCallbackAttempt
	if err := json.Unmarshal([]byte(fixture.waitState(t, id, "completed")), &attempts); err != nil || len(attempts) != 3 || attempts[0].HTTPStatus != http.StatusServiceUnavailable || attempts[1].Attempt != 2 {
		t.Fatal("retry outcomes were not recorded")
	}
}

func TestEmailCallbackStopsWhenPolicyIsRemoved(t *testing.T) {
	first := make(chan struct{}, 1)
	var count atomic.Int32
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if count.Add(1) == 1 {
			first <- struct{}{}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	config.EmailWebhookEventDelay = time.Second
	id := fixture.capture(t)
	Start()
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("first callback did not arrive")
	}
	if err := os.WriteFile(fixture.policy, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	fixture.waitState(t, id, "stopped")
	if count.Load() != 1 {
		t.Fatal("callback continued after the destination was removed")
	}
}

func TestEmailCallbackResumesPendingWorkAfterRestart(t *testing.T) {
	events := make(chan string, 3)
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []struct {
			Event string `json:"event"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload) == 1 {
			events <- payload[0].Event
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	id := fixture.capture(t)
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	Start()
	for _, want := range []string{"processed", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("pending callback did not resume")
		}
	}
	fixture.waitState(t, id, "completed")
}

func TestEmailCallbackDoesNotFollowRedirect(t *testing.T) {
	var redirected atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(other.Close)
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	id := fixture.capture(t)
	Start()
	var attempts []storage.EmailCallbackAttempt
	if err := json.Unmarshal([]byte(fixture.waitState(t, id, "failed")), &attempts); err != nil || len(attempts) != 1 || attempts[0].HTTPStatus != http.StatusFound || redirected.Load() {
		t.Fatal("callback followed a redirect or did not record its failure")
	}
}

func TestEmailCallbackStopsWhenSigningKeyChanges(t *testing.T) {
	var sent atomic.Bool
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	first, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	config.EmailWebhookSigningKey = "synthetic-key"
	config.SetEmailWebhookPrivateKey(first)
	id := fixture.capture(t)
	second, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	config.SetEmailWebhookPrivateKey(second)
	Start()
	fixture.waitState(t, id, "stopped")
	if sent.Load() {
		t.Fatal("callback was sent with a different signing key")
	}
}

func TestEmailCallbackLostLeaseCannotSend(t *testing.T) {
	var sent atomic.Bool
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	fixture.capture(t)
	job, err := storage.ClaimEmailCallbackJob(context.Background(), time.Now().Add(time.Second))
	if err != nil || job == nil {
		t.Fatalf("callback could not be claimed: %v", err)
	}
	if _, err := fixture.db.Exec(`UPDATE email_callback_jobs SET LeaseToken = 'another-worker' WHERE ID = ?`, job.ID); err != nil {
		t.Fatal(err)
	}
	result := post(context.Background(), job, job.Events[job.Step])
	if !result.leaseLost || sent.Load() {
		t.Fatal("a worker that lost its lease sent a callback")
	}
}

func TestEmailCallbackProgressFailureRetriesTheSameEvent(t *testing.T) {
	events := make(chan string, 4)
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []struct {
			Event string `json:"event"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload) == 1 {
			events <- payload[0].Event
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	if _, err := fixture.db.Exec(`CREATE TRIGGER reject_email_callback_progress BEFORE UPDATE OF Step ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	id := fixture.capture(t)
	Start()
	select {
	case event := <-events:
		if event != "processed" {
			t.Fatalf("first event was %s", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first event was not delivered")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var lease string
		var step int
		if err := fixture.db.QueryRow(`SELECT LeaseToken, Step FROM email_callback_jobs WHERE RecordID = ?`, id).Scan(&lease, &step); err != nil {
			t.Fatal(err)
		}
		if lease == "" && step == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("failed progress was not retained for retry")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := fixture.db.Exec(`DROP TRIGGER reject_email_callback_progress`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"processed", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("callback did not recover after progress storage was restored")
		}
	}
	fixture.waitState(t, id, "completed")
}
