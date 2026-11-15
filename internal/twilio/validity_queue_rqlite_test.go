package twilio

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestRqliteSMSValidityQueueRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_QUEUE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldToken, oldWebhook, oldDelay, oldHold, oldDefault := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay, config.SMSQueueHold, config.SMSDefaultValiditySeconds
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay, config.SMSQueueHold, config.SMSDefaultValiditySeconds = oldDB, oldTenant, oldLocal, oldOpen, oldToken, oldWebhook, oldDelay, oldHold, oldDefault
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = target.String(), config.DBTenantID("sms_queue_api_1115"), false, false
	config.TwilioWebhookURL, config.TwilioCallbackDelay, config.SMSQueueHold, config.SMSDefaultValiditySeconds = "", 0, 2*time.Second, 1
	setup()
	defer storage.Close()
	const secret = "synthetic-rqlite-queue-secret"
	config.TwilioAuthToken = secret
	type event struct {
		status, code string
		signed       bool
	}
	events := make(chan event, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- event{r.FormValue("MessageStatus"), r.FormValue("ErrorCode"), validSignature(r, secret)}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"synthetic rqlite queue"}, "StatusCallback": {receiver.URL + "/status"}}
	response := makeRequest(t, "ACsynthetic", form, secret)
	var created twilioMessageResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.SID == "" {
		t.Fatalf("create returned %d: %s", response.Code, response.Body.String())
	}
	message, err := storage.GetSMS(created.SID)
	if err != nil || message.Queue == nil || message.Queue.State != "queued" {
		t.Fatal("rqlite did not persist the queue")
	}
	storage.Close()
	time.Sleep(1100 * time.Millisecond)
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	StartScheduledSMSWorker()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		message, err = storage.GetSMS(created.SID)
		if err == nil && message.Queue != nil && message.Queue.State == "expired" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil || message.Queue == nil || message.Queue.State != "expired" || message.Queue.ErrorCode != 30036 {
		t.Fatalf("rqlite queue did not recover: %v", err)
	}
	for _, want := range []event{{"queued", "", true}, {"failed", "30036", true}} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("callback %#v, want %#v", got, want)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("rqlite callback did not recover")
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.SetBasicAuth("ACsynthetic", secret)
	r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic", "MessageSid": created.SID})
	w := httptest.NewRecorder()
	FetchMessage(w, r)
	var fetched twilioMessageResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &fetched) != nil || fetched.Status != "failed" || fetched.ErrorCode != float64(30036) || fetched.DateSent != nil || fetched.NumSegments != "0" {
		t.Fatal("rqlite fetch disagreed with queue")
	}
	r = httptest.NewRequest(http.MethodGet, "/2010-04-01/Accounts/ACsynthetic/Messages.json", nil)
	r.SetBasicAuth("ACsynthetic", secret)
	r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
	w = httptest.NewRecorder()
	ListMessages(w, r)
	var page struct {
		Messages []twilioMessageResponse `json:"messages"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].Status != "failed" || page.Messages[0].ErrorCode != float64(30036) || page.Messages[0].DateSent != nil || page.Messages[0].NumSegments != "0" {
		t.Fatal("rqlite list disagreed with queue")
	}

	config.SMSQueueHold = 0
	direct := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"direct rqlite"}, "ValidityPeriod": {"1"}}
	response = makeRequest(t, "ACsynthetic", direct, secret)
	var directResult twilioMessageResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &directResult) != nil {
		t.Fatalf("zero hold returned %d", response.Code)
	}
	message, err = storage.GetSMS(directResult.SID)
	if err != nil || message.Queue == nil || message.Queue.State != "handed_off" {
		t.Fatal("rqlite zero hold did not hand off atomically")
	}

	config.SMSQueueHold = 2 * time.Second
	scheduled := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"scheduled rqlite"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}}
	response = makeRequest(t, "ACsynthetic", scheduled, secret)
	var pending twilioMessageResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &pending) != nil || pending.Status != "scheduled" {
		t.Fatalf("scheduled create returned %d", response.Code)
	}
	message, err = storage.GetSMS(pending.SID)
	if err != nil || message.Queue == nil || message.Queue.State != "pending" || message.Queue.Deadline != nil {
		t.Fatal("scheduled rqlite message started its queue early")
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	past := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := db.Exec(`UPDATE `+config.TenantID+`sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, pending.SID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		message, err = storage.GetSMS(pending.SID)
		if err == nil && message.Queue != nil && message.Queue.State == "expired" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil || message.Queue == nil || message.Queue.State != "expired" || message.Queue.EnteredAt == nil || message.Queue.EnteredAt.UnixMilli() <= past {
		t.Fatal("scheduled rqlite queue did not start at release and expire")
	}
}
