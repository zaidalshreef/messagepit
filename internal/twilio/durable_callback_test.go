package twilio

import (
	"context"
	"database/sql"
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
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/sirupsen/logrus"
)

func TestScopedCallbackPersistsSignedEventsWithoutCredential(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "durable-callback.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, token := scopedCallbackSetup(t, false)
	entered := make(chan string, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case entered <- r.Header.Get("X-Twilio-Signature"):
		default:
		}
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() {
		releaseOnce.Do(func() { close(release) })
		receiver.Close()
	}()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d: %s", response.Code, response.Body.String())
	}
	var firstSignature string
	select {
	case firstSignature = <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first callback did not reach the receiver")
	}
	var message struct {
		SID string `json:"sid"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var target, storedToken, encoded string
	err = database.QueryRow(`SELECT CallbackURL, TokenID, Events FROM sms_callback_jobs WHERE RecordID = ?`, message.SID).Scan(&target, &storedToken, &encoded)
	if err != nil {
		t.Fatalf("accepted callback was not durably queued: %v", err)
	}
	var events []struct {
		Status    string `json:"status"`
		Body      string `json:"body"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal([]byte(encoded), &events); err != nil || len(events) != 3 || events[0].Status != "queued" || events[0].Signature != firstSignature {
		t.Fatal("persisted callback events or signature were incorrect")
	}
	if target != receiver.URL+"/status" || storedToken != token.ID || strings.Contains(encoded, secret) || strings.Contains(target, secret) || strings.Contains(storedToken, secret) {
		t.Fatal("durable callback lost its scope or retained the credential")
	}
	releaseOnce.Do(func() { close(release) })
}

func TestScopedCallbackStorageFailureRedactsDatabaseError(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "callback-log.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, _ := scopedCallbackSetup(t, false)
	target := "http://127.0.0.1:19080/private-target?token=synthetic-target-secret"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`CREATE TRIGGER reject_callback_log BEFORE INSERT ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic-database-private-marker'); END`); err != nil {
		t.Fatal(err)
	}
	var logs callbackLogBuffer
	log := logger.Log()
	oldLevel, oldOutput := log.GetLevel(), log.Out
	log.SetOutput(&logs)
	log.SetLevel(logrus.DebugLevel)
	defer func() { log.SetLevel(oldLevel); log.SetOutput(oldOutput) }()
	response := scopedSend(t, target, secret, "+15552223333")
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("storage failure returned %d", response.Code)
	}
	for _, value := range []string{"synthetic-database-private-marker", "synthetic-target-secret", secret, "+15552223333", "123456"} {
		if strings.Contains(logs.String(), value) {
			t.Fatal("callback storage error log exposed private data")
		}
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("failed callback queue left a captured message")
	}
}

func TestScopedCallbackQueueCapacityRejectsBeforeCapture(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "callback-capacity.db")
	t.Cleanup(func() { config.Database = oldDB })
	_, _ = scopedCallbackSetup(t, true)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer receiver.Close()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	for range storage.MaxSMSCallbackJobs {
		id, err := storage.NewTwilioSMSID(false)
		if err != nil {
			t.Fatal(err)
		}
		step := statusStep{Status: "queued"}
		event := storage.SMSCallbackEvent{Status: step.Status, Body: smsCallbackParams(id, "account", "recipient", "sender", "", false, step).Encode()}
		job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: storage.LegacyEnvironmentID, CallbackURL: target, Events: []storage.SMSCallbackEvent{event}}
		if _, err := storage.StoreTwilioSMSWithCallback(context.Background(), storage.LegacyEnvironmentID, nil, "", storage.SMSMessage{From: "sender", To: "recipient", Body: "synthetic"}, job); err != nil {
			t.Fatal(err)
		}
	}
	response := scopedSend(t, target, "", "+15552223333")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("full durable queue returned %d", response.Code)
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != uint64(storage.MaxSMSCallbackJobs) {
		t.Fatal("full queue left an extra capture")
	}
	if err := storage.DeleteAllSMS(); err != nil {
		t.Fatal(err)
	}
	response = scopedSend(t, target, "", "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("queue did not recover after cleanup: %d", response.Code)
	}
	waitForScopedCallbacks(t)
}

func TestScopedCallbackLostLeaseCannotSend(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "callback-stale-lease.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, token := scopedCallbackSetup(t, false)
	var received atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	id, err := storage.NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	step := statusStep{Status: "queued"}
	params := smsCallbackParams(id, "account", "recipient", "sender", "", false, step)
	event := storage.SMSCallbackEvent{Status: step.Status, Body: params.Encode(), Signature: smsCallbackSignature(target, params, secret)}
	job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: storage.LegacyEnvironmentID, TokenID: token.ID, CallbackURL: target, Events: []storage.SMSCallbackEvent{event}}
	if _, err := storage.StoreTwilioSMSWithCallback(context.Background(), storage.LegacyEnvironmentID, &token, "", storage.SMSMessage{From: "sender", To: "recipient", Body: "synthetic"}, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := storage.ClaimSMSCallbackJob(context.Background(), id, time.Now().Add(time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("callback lease missing: %v", err)
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`UPDATE sms_callback_jobs SET LeaseToken = 'another-worker' WHERE RecordID = ?`, id); err != nil {
		t.Fatal(err)
	}
	_ = postScopedCallback(context.Background(), claimed, event)
	if received.Load() {
		t.Fatal("a worker that lost its lease sent a callback")
	}
}

func TestScopedCallbackRecoversAfterProgressWriteFailure(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "callback-progress-failure.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, _ := scopedCallbackSetup(t, false)
	events := make(chan string, 6)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- r.FormValue("MessageStatus")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`CREATE TRIGGER reject_callback_progress BEFORE UPDATE OF Step ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	defer database.Exec(`DROP TRIGGER IF EXISTS reject_callback_progress`)
	StartScopedCallbackWorker()
	response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	var message struct {
		SID string `json:"sid"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-events:
		if got != "queued" {
			t.Fatalf("initial callback was %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("initial callback did not arrive")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var lease string
		var step int
		if err := database.QueryRow(`SELECT Step, LeaseToken FROM sms_callback_jobs WHERE RecordID = ?`, message.SID).Scan(&step, &lease); err != nil {
			t.Fatal(err)
		}
		if step == 0 && lease == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("failed progress was not retained for retry")
		}
		time.Sleep(20 * time.Millisecond)
	}
	report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
	if err != nil || report == nil || report.State != storage.CallbackRunning || len(report.Attempts) != 0 {
		t.Fatal("failed progress left a partial report")
	}
	if _, err := database.Exec(`DROP TRIGGER reject_callback_progress`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"queued", "sent", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("retried callback was %q, want %q", got, want)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("callback %s did not recover", want)
		}
	}
}

func TestScopedCallbackRetriesUncertainEventAfterRestart(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "callback-uncertain.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, _ := scopedCallbackSetup(t, false)
	release := make(chan struct{})
	var releaseOnce sync.Once
	events := make(chan string, 6)
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if !validSignature(r, secret) {
			t.Error("callback signature was invalid")
		}
		events <- r.FormValue("MessageStatus")
		if calls.Add(1) == 1 {
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() {
		releaseOnce.Do(func() { close(release) })
		receiver.Close()
	}()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	select {
	case got := <-events:
		if got != "queued" {
			t.Fatalf("first callback was %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first callback did not arrive")
	}
	storage.Close()
	releaseOnce.Do(func() { close(release) })
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	StartScopedCallbackWorker()
	for _, want := range []string{"queued", "sent", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("callback after uncertain outcome was %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("callback %s did not arrive after restart", want)
		}
	}
}

func TestScopedCallbackRechecksRevocationAfterRestart(t *testing.T) {
	for _, revoked := range []string{"token", "policy", "record", "mode"} {
		t.Run(revoked, func(t *testing.T) {
			oldDB := config.Database
			config.Database = filepath.Join(t.TempDir(), "callback-revocation.db")
			t.Cleanup(func() { config.Database = oldDB })
			secret, token := scopedCallbackSetup(t, false)
			config.TwilioCallbackDelay = time.Second
			events := make(chan string, 4)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- r.FormValue("MessageStatus")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			policy := setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
			response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
			if response.Code != http.StatusCreated {
				t.Fatalf("send returned %d", response.Code)
			}
			var message struct {
				SID string `json:"sid"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-events:
				if got != "queued" {
					t.Fatal("unexpected initial callback")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("initial callback did not arrive")
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
				if err != nil {
					t.Fatal(err)
				}
				if report != nil && len(report.Attempts) == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("initial progress was not recorded")
				}
				time.Sleep(10 * time.Millisecond)
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			switch revoked {
			case "token":
				if err := storage.RevokeServiceToken(context.Background(), token.EnvironmentID, token.ID); err != nil {
					t.Fatal(err)
				}
			case "policy":
				if err := os.WriteFile(policy, []byte(`{"targets":[]}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "record":
				if err := storage.DeleteEnvironmentRecord(context.Background(), "sms", message.SID, storage.LegacyEnvironmentID); err != nil {
					t.Fatal(err)
				}
			case "mode":
				config.LocalAuth, config.OpenWorkspace = false, true
			}
			StartScopedCallbackWorker()
			deadline = time.Now().Add(4 * time.Second)
			for revoked != "record" {
				report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
				if err != nil {
					t.Fatal(err)
				}
				if report != nil && report.State == storage.CallbackStopped {
					if len(report.Attempts) != 2 || report.Attempts[1].Outcome != storage.CallbackBlocked {
						t.Fatal("revocation report did not record the blocked event")
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("revoked callback did not stop")
				}
				time.Sleep(20 * time.Millisecond)
			}
			if revoked == "record" {
				time.Sleep(1500 * time.Millisecond)
			}
			select {
			case got := <-events:
				t.Fatalf("callback continued after %s: %q", revoked, got)
			default:
			}
		})
	}
}

func TestScopedCallbackResumesSignedSequenceAfterRestart(t *testing.T) {
	for _, open := range []bool{false, true} {
		name := "local"
		if open {
			name = "open"
		}
		t.Run(name, func(t *testing.T) {
			oldDB := config.Database
			config.Database = filepath.Join(t.TempDir(), "callback-restart.db")
			t.Cleanup(func() { config.Database = oldDB })
			secret, _ := scopedCallbackSetup(t, open)
			if open {
				secret = "synthetic-open-signing-key"
				config.TwilioAuthToken = secret
			}
			config.TwilioCallbackDelay = 2 * time.Second
			type received struct {
				status string
				valid  bool
			}
			events := make(chan received, 6)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- received{status: r.FormValue("MessageStatus"), valid: validSignature(r, secret)}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
			requestSecret := secret
			if open {
				requestSecret = ""
			}
			response := scopedSend(t, receiver.URL+"/status", requestSecret, "+15552223333")
			if response.Code != http.StatusCreated {
				t.Fatalf("send returned %d", response.Code)
			}
			var message struct {
				SID string `json:"sid"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
				t.Fatal(err)
			}
			select {
			case event := <-events:
				if event.status != "queued" || !event.valid {
					t.Fatal("initial signed callback was incorrect")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("initial callback did not arrive")
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
				if err != nil {
					t.Fatal(err)
				}
				if report != nil && len(report.Attempts) == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("first callback progress was not persisted")
				}
				time.Sleep(10 * time.Millisecond)
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			StartScopedCallbackWorker()
			for _, want := range []string{"sent", "delivered"} {
				select {
				case event := <-events:
					if event.status != want || !event.valid {
						t.Fatalf("resumed callback = %q, valid=%v; want %q", event.status, event.valid, want)
					}
				case <-time.After(7 * time.Second):
					t.Fatalf("resumed %s callback did not arrive", want)
				}
			}
			waitForScopedCallbacks(t)
			report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
			if err != nil || report == nil || report.State != storage.CallbackCompleted || len(report.Attempts) != 3 {
				t.Fatalf("resumed report is incomplete: %+v, %v", report, err)
			}
		})
	}
}

func TestScopedCallbackPreservesJobDuringAuthorizationStorageFailure(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "callback-auth-failure.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, _ := scopedCallbackSetup(t, false)
	first := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	events := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		status := r.FormValue("MessageStatus")
		events <- status
		if status == "queued" {
			first <- struct{}{}
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() {
		releaseOnce.Do(func() { close(release) })
		receiver.Close()
	}()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	StartScopedCallbackWorker()
	response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	var message struct {
		SID string `json:"sid"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("initial callback did not arrive")
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`ALTER TABLE service_tokens RENAME TO unavailable_service_tokens`); err != nil {
		t.Fatal(err)
	}
	restored := false
	defer func() {
		if !restored {
			_, _ = database.Exec(`ALTER TABLE unavailable_service_tokens RENAME TO service_tokens`)
		}
	}()
	releaseOnce.Do(func() { close(release) })
	deadline := time.Now().Add(4 * time.Second)
	for {
		report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
		if err != nil {
			t.Fatal(err)
		}
		if report != nil && report.State == storage.CallbackStopped {
			t.Fatal("temporary authorization storage failure stopped the callback")
		}
		var step int
		var lease string
		err = database.QueryRow(`SELECT Step, LeaseToken FROM sms_callback_jobs WHERE RecordID = ?`, message.SID).Scan(&step, &lease)
		if err == nil && step == 1 && lease == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("callback was not retained for retry after storage failure")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := database.Exec(`ALTER TABLE unavailable_service_tokens RENAME TO service_tokens`); err != nil {
		t.Fatal(err)
	}
	restored = true
	for _, want := range []string{"queued", "sent", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("recovered callback status %q, want %q", got, want)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("callback %s did not arrive after storage recovered", want)
		}
	}
}
