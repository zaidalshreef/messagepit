package twilio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScheduledSMSWorkerDeliversDueAndCanceledCallbacks(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldDelay, oldToken, oldWebhook := config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken, config.TwilioWebhookURL
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken, config.TwilioWebhookURL = oldPolicy, oldDelay, oldToken, oldWebhook
			})
			f := newSMSListFixture(t, mode)
			config.TwilioCallbackDelay, config.TwilioWebhookURL = 0, ""
			secret := f.writer
			if mode == "open" {
				secret, config.TwilioAuthToken = "synthetic-schedule-signing-key", "synthetic-schedule-signing-key"
			}
			type event struct{ id, status, service string }
			events := make(chan event, 8)
			var target string
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil || !validSignature(r, secret) {
					t.Error("scheduled callback signature did not match")
					w.WriteHeader(http.StatusForbidden)
					return
				}
				events <- event{r.FormValue("MessageSid"), r.FormValue("MessageStatus"), r.FormValue("MessagingServiceSid")}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target = receiver.URL + "/status"
			var captures <-chan scopedevents.Capture
			if mode != "standalone" {
				setScopedPolicy(t, f.env, target)
				var stop func()
				var err error
				captures, stop, err = scopedevents.SubscribeCaptures(f.env)
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
			}
			makeSchedule := func() string {
				t.Helper()
				form := url.Values{"MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}, "StatusCallback": {target}}
				response := createSMSBodyForLimitTest(f, "Synthetic code 123456", f.writer, form)
				var created twilioMessageResponse
				if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.SID == "" || created.Status != "scheduled" {
					t.Fatalf("scheduled callback request returned %d", response.Code)
				}
				return created.SID
			}
			waitEvent := func(id, status string) {
				t.Helper()
				select {
				case got := <-events:
					if got.id != id || got.status != status || got.service != "MG0123456789abcdef0123456789abcdef" {
						t.Fatalf("callback %s, want %s with its service identity", got.status, status)
					}
				case <-time.After(6 * time.Second):
					t.Fatalf("missing %s callback", status)
				}
			}
			StartScopedCallbackWorker()
			StartScheduledSMSWorker()
			canceledID := makeSchedule()
			select {
			case <-events:
				t.Fatal("callback was sent before the due time")
			case <-time.After(150 * time.Millisecond):
			}
			canceled := updateSMSRequest("ACsynthetic", canceledID, f.writer, f.env, "Status=canceled")
			var canceledMessage twilioMessageResponse
			if canceled.Code != http.StatusOK || json.Unmarshal(canceled.Body.Bytes(), &canceledMessage) != nil || canceledMessage.Status != "canceled" {
				t.Fatal("public cancellation did not return a canceled message")
			}
			waitEvent(canceledID, "canceled")
			if mode != "standalone" {
				waitForScopedCallbacks(t)
			}
			cancelDB := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer cancelDB.Close()
			deadline := time.Now().Add(5 * time.Second)
			for {
				var next int64
				if err := cancelDB.QueryRow(`SELECT ScheduledWorkNext FROM sms_mailbox WHERE ID = ?`, canceledID).Scan(&next); err != nil {
					t.Fatal(err)
				} else if next == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("canceled callback work did not finish")
				}
				time.Sleep(20 * time.Millisecond)
			}
			past := time.Now().Add(-time.Second).UnixMilli()
			if _, err := cancelDB.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, CanceledAt = ? WHERE ID = ?`, past, past-1000, canceledID); err != nil {
				t.Fatal(err)
			}
			select {
			case <-events:
				t.Fatal("canceled SMS sent a due callback")
			case <-time.After(1200 * time.Millisecond):
			}
			if captures != nil {
				select {
				case <-captures:
					t.Fatal("canceled scheduled SMS emitted a capture event")
				default:
				}
			}
			_ = cancelDB.Close()
			dueID := makeSchedule()
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			StartScopedCallbackWorker()
			StartScheduledSMSWorker()
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			past = time.Now().Add(-time.Second).UnixMilli()
			if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, dueID); err != nil {
				t.Fatal(err)
			}
			for _, status := range []string{"queued", "sent", "delivered"} {
				waitEvent(dueID, status)
			}
			if captures != nil {
				select {
				case event := <-captures:
					if event.ID != dueID {
						t.Fatal("wrong SMS was announced at release")
					}
				case <-time.After(2 * time.Second):
					t.Fatal("due scheduled SMS did not emit a capture event")
				}
			}
			if mode != "standalone" {
				waitForScopedCallbacks(t)
			}
		})
	}
}

func TestScheduledSMSWorkerRechecksCallbackPolicy(t *testing.T) {
	oldPolicy, oldDelay, oldWebhook := config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioWebhookURL
	t.Cleanup(func() {
		config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioWebhookURL = oldPolicy, oldDelay, oldWebhook
	})
	f := newSMSListFixture(t, "local")
	config.TwilioCallbackDelay, config.TwilioWebhookURL = 0, ""
	calls := make(chan struct{}, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	policy := setScopedPolicy(t, f.env, receiver.URL+"/status")
	captures, stop, err := scopedevents.SubscribeCaptures(f.env)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	form := url.Values{"MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}, "StatusCallback": {receiver.URL + "/status"}}
	response := createSMSBodyForLimitTest(f, "synthetic", f.writer, form)
	var message twilioMessageResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.Status != "scheduled" {
		t.Fatal("scheduled callback was not accepted")
	}
	if err := os.WriteFile(policy, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, message.SID); err != nil {
		t.Fatal(err)
	}
	StartScopedCallbackWorker()
	StartScheduledSMSWorker()
	deadline := time.Now().Add(6 * time.Second)
	for {
		report, err := storage.ReadSMSCallbackReport(context.Background(), f.env, message.SID)
		if err != nil {
			t.Fatal(err)
		}
		if report != nil && report.State == storage.CallbackStopped {
			if len(report.Attempts) != 1 || report.Attempts[0].Outcome != storage.CallbackBlocked {
				t.Fatal("revoked policy did not record the blocked callback")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("revoked callback policy did not stop work")
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case event := <-captures:
		if event.ID != message.SID {
			t.Fatal("wrong capture was released")
		}
	default:
		t.Fatal("authorized message was not released after policy revocation")
	}
	select {
	case <-calls:
		t.Fatal("revoked policy allowed a callback")
	default:
	}
}

func TestScheduledSMSMissingCallbackPolicy(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL
			t.Cleanup(func() { config.ScopedCallbackPolicyFile, config.TwilioWebhookURL = oldPolicy, oldWebhook })
			f := newSMSListFixture(t, mode)
			config.ScopedCallbackPolicyFile, config.TwilioWebhookURL = "", ""
			form := url.Values{"MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}, "StatusCallback": {"http://127.0.0.1:19081/status"}}
			response := createSMSBodyForLimitTest(f, "synthetic", f.writer, form)
			var message twilioMessageResponse
			if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.Status != "scheduled" {
				t.Fatal("schedule with no callback policy was rejected")
			}
			if response := updateSMSRequest("ACsynthetic", message.SID, f.writer, f.env, "Status=canceled"); response.Code != http.StatusOK {
				t.Fatal("schedule with no callback policy could not be canceled")
			}
			report, err := storage.ReadSMSCallbackReport(context.Background(), f.env, message.SID)
			if err != nil || report != nil {
				t.Fatal("missing policy unexpectedly created a callback report")
			}
		})
	}
}
