package twilio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestForcedMMSCallbacksAreSignedAndScoped(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
			secret := f.writer
			if mode == "open" {
				secret, config.TwilioAuthToken = "synthetic-open-mms-secret", "synthetic-open-mms-secret"
			}
			type event struct {
				status, sentAs, id string
				signed             bool
			}
			events := make(chan event, 8)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				events <- event{r.FormValue("MessageStatus"), r.FormValue("SentAs"), r.FormValue("MessageSid"), validSignature(r, secret)}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target := receiver.URL + "/status"
			if mode != "standalone" {
				setScopedPolicy(t, f.env, target)
			}
			for _, forced := range []bool{true, false} {
				form := url.Values{"StatusCallback": {target}}
				if forced {
					form.Set("SendAsMms", "true")
				}
				w := createSMSBodyForLimitTest(f, "Synthetic message", f.writer, form)
				var created twilioMessageResponse
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil {
					t.Fatalf("capture returned %d", w.Code)
				}
				for _, status := range []string{"queued", "sent", "delivered"} {
					select {
					case got := <-events:
						want := ""
						if forced && status == "delivered" {
							want = "MMS"
						}
						if got.status != status || got.sentAs != want || got.id != created.SID || !got.signed {
							t.Fatalf("%s callback lost mode, identity or signature", status)
						}
					case <-time.After(5 * time.Second):
						t.Fatalf("missing %s callback", status)
					}
				}
				if mode != "standalone" {
					waitForScopedCallbacks(t)
				}
			}
			failure := createSMSBodyForLimitTest(f, "Synthetic message", f.writer, url.Values{"SendAsMms": {"true"}, "StatusCallback": {target}, "To": {"+15005550011"}})
			var failed twilioMessageResponse
			if failure.Code != http.StatusCreated || json.Unmarshal(failure.Body.Bytes(), &failed) != nil {
				t.Fatal("failure scenario capture failed")
			}
			for _, status := range []string{"queued", "sent", "undelivered"} {
				select {
				case got := <-events:
					if got.status != status || got.sentAs != "" || got.id != failed.SID || !got.signed {
						t.Fatalf("%s callback incorrectly reported MMS delivery", status)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("missing %s callback", status)
				}
			}
			if mode != "standalone" {
				waitForScopedCallbacks(t)
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("forced MMS crossed environment scope")
				}
			}
		})
	}
}

func TestForcedMMSManualStatusIncludesDeliveryMode(t *testing.T) {
	actor, _ := simulatedStatusSetup(t)
	id, err := storage.StoreTwilioSMS(context.Background(), storage.LegacyEnvironmentID, nil, "", false, storage.SMSMessage{From: "sender", To: "recipient", Body: "synthetic", AccountSID: "account", ForcedMMS: true})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 3)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || !validSignature(r, "synthetic-simulator-signing-key") {
			t.Error("manual callback signature failed")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- r.FormValue("MessageStatus") + ":" + r.FormValue("SentAs")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, SimulatedSMSStatus{AccountSID: "account", CallbackURL: target, Scenario: "delivered"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"queued:", "sent:", "delivered:MMS"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("callback %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("missing %s", want)
		}
	}
	waitForScopedCallbacks(t)
}

func TestForcedMMSScheduledCallbacksSurviveReopenAndCancellation(t *testing.T) {
	const service = "MG0123456789abcdef0123456789abcdef"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
			secret := f.writer
			if mode == "open" {
				secret, config.TwilioAuthToken = "synthetic-open-mms-secret", "synthetic-open-mms-secret"
			}
			type event struct {
				status, sentAs, id string
				signed             bool
			}
			events := make(chan event, 5)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				events <- event{r.FormValue("MessageStatus"), r.FormValue("SentAs"), r.FormValue("MessageSid"), validSignature(r, secret)}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target := receiver.URL + "/status"
			if mode != "standalone" {
				setScopedPolicy(t, f.env, target)
			}
			makeScheduled := func() string {
				t.Helper()
				form := url.Values{"SendAsMms": {"true"}, "MessagingServiceSid": {service}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}, "StatusCallback": {target}}
				w := createSMSBodyForLimitTest(f, strings.Repeat("x", 161), f.writer, form)
				var result twilioMessageResponse
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Status != "scheduled" || result.NumSegments != "0" || !strings.HasPrefix(result.SID, "MM") {
					t.Fatal("forced MMS schedule was not saved")
				}
				return result.SID
			}
			wait := func(id, status, sentAs string) {
				t.Helper()
				select {
				case got := <-events:
					if got.id != id || got.status != status || got.sentAs != sentAs || !got.signed {
						t.Fatalf("invalid %s scheduled callback", status)
					}
				case <-time.After(6 * time.Second):
					t.Fatalf("missing %s scheduled callback", status)
				}
			}
			StartScopedCallbackWorker()
			StartScheduledSMSWorker()
			canceled := makeScheduled()
			if w := updateSMSRequest("ACsynthetic", canceled, f.writer, f.env, "Status=canceled"); w.Code != http.StatusOK {
				t.Fatal("forced MMS cancellation failed")
			}
			wait(canceled, "canceled", "")
			if mode != "standalone" {
				waitForScopedCallbacks(t)
			}
			cancelDB := openFetchFixtureDB(t, config.Database, 5*time.Second)
			deadline := time.Now().Add(5 * time.Second)
			for {
				var next int64
				if err := cancelDB.QueryRow(`SELECT ScheduledWorkNext FROM sms_mailbox WHERE ID = ?`, canceled).Scan(&next); err != nil {
					t.Fatal(err)
				}
				if next == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("canceled callback did not finish")
				}
				time.Sleep(20 * time.Millisecond)
			}
			_ = cancelDB.Close()
			due := makeScheduled()
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			StartScopedCallbackWorker()
			StartScheduledSMSWorker()
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			past := time.Now().Add(-time.Second).UnixMilli()
			if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, due); err != nil {
				t.Fatal(err)
			}
			wait(due, "queued", "")
			wait(due, "sent", "")
			wait(due, "delivered", "MMS")
			if mode != "standalone" {
				waitForScopedCallbacks(t)
			}
			var got twilioMessageResponse
			fetched := fetchSMSBodyForLimitTest(f, due, f.viewer)
			if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &got) != nil || got.NumSegments != "1" || got.Status != "delivered" {
				t.Fatal("forced MMS mode did not survive release")
			}
		})
	}
}
