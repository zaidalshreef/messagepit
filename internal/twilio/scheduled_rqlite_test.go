package twilio

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestRqliteScheduledSMSAPIAndRestart(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_SCHEDULE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldToken, oldWebhook, oldDelay := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldDB, oldTenant, oldLocal, oldOpen, oldToken, oldWebhook, oldDelay
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = target.String(), config.DBTenantID("twilio_schedule_rqlite"), false, false
	config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay = "", "", 0
	setup()
	defer storage.Close()
	create := func() twilioMessageResponse {
		t.Helper()
		form := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"synthetic"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}}
		response := makeRequest(t, "ACsynthetic", form, "")
		var message twilioMessageResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.Status != "scheduled" || message.SID == "" {
			t.Fatalf("rqlite scheduled create returned %d", response.Code)
		}
		return message
	}
	canceled := create()
	response := updateSMSRequest("ACsynthetic", canceled.SID, "", "", "Status=canceled")
	var canceledMessage twilioMessageResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &canceledMessage) != nil || canceledMessage.Status != "canceled" {
		t.Fatalf("rqlite cancellation returned %d", response.Code)
	}
	due := create()
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE twilio_schedule_rqlite_sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, due.SID); err != nil {
		t.Fatal(err)
	}
	StartScheduledSMSWorker()
	deadline := time.Now().Add(6 * time.Second)
	for {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic", "MessageSid": due.SID})
		w := httptest.NewRecorder()
		FetchMessage(w, r)
		var fetched twilioMessageResponse
		if w.Code == http.StatusOK && json.Unmarshal(w.Body.Bytes(), &fetched) == nil && fetched.Status == "delivered" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("rqlite scheduled release did not recover: HTTP %d", w.Code)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRqliteScheduledSMSCallbacksAfterRestart(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_SCHEDULE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldToken, oldWebhook, oldDelay := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldDB, oldTenant, oldLocal, oldOpen, oldToken, oldWebhook, oldDelay
	})
	const secret = "synthetic-rqlite-schedule-secret"
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = target.String(), config.DBTenantID("twilio_schedule_callbacks"), false, false
	config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay = secret, "", 0
	setup()
	config.TwilioAuthToken = secret // The shared fixture clears the standalone token.
	defer storage.Close()
	oldCapture := storage.WebhookFunc
	var captures atomic.Int32
	storage.WebhookFunc = func(any) { captures.Add(1) }
	t.Cleanup(func() { storage.WebhookFunc = oldCapture })
	type event struct{ id, status string }
	events := make(chan event, 8)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || !validSignature(r, secret) {
			t.Error("rqlite scheduled callback signature did not match")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		events <- event{r.FormValue("MessageSid"), r.FormValue("MessageStatus")}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	create := func() string {
		t.Helper()
		form := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"synthetic"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}, "StatusCallback": {receiver.URL + "/status"}}
		response := makeRequest(t, "ACsynthetic", form, secret)
		var message twilioMessageResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.Status != "scheduled" {
			t.Fatalf("rqlite scheduled callback create returned %d", response.Code)
		}
		return message.SID
	}
	canceledID, dueID := create(), create()
	if response := updateSMSRequest("ACsynthetic", canceledID, secret, "", "Status=canceled"); response.Code != http.StatusOK {
		t.Fatalf("rqlite cancellation returned %d", response.Code)
	}
	if captures.Load() != 0 {
		t.Fatal("rqlite schedule or cancellation emitted a capture")
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	StartScheduledSMSWorker()
	waitEvent := func(id, status string) {
		t.Helper()
		select {
		case got := <-events:
			if got.id != id || got.status != status {
				t.Fatalf("rqlite callback %s, want %s", got.status, status)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("missing rqlite %s callback", status)
		}
	}
	waitEvent(canceledID, "canceled")
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE twilio_schedule_callbacks_sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, dueID); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"queued", "sent", "delivered"} {
		waitEvent(dueID, status)
	}
	if captures.Load() != 1 {
		t.Fatal("rqlite due release did not emit exactly one capture")
	}
	select {
	case <-events:
		t.Fatal("rqlite scheduled work emitted an extra callback")
	case <-time.After(1200 * time.Millisecond):
	}
}
