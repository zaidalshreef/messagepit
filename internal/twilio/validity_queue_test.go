package twilio

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func setQueueScenario(t *testing.T, db *sql.DB, f smsListFixture, hold, validity int) {
	t.Helper()
	if f.env == "" {
		config.SMSQueueHold = time.Duration(hold) * time.Second
		config.SMSDefaultValiditySeconds = validity
		return
	}
	value, _ := json.Marshal(storage.SMSQueueSettings{HoldSeconds: hold, DefaultValiditySeconds: validity})
	_, err := db.Exec(`INSERT INTO settings (Key, Value) VALUES (?, ?) ON CONFLICT(Key) DO UPDATE SET Value = excluded.Value`, "ManagedSMSQueueSettingsV1:"+f.env, string(value))
	if err != nil {
		t.Fatal(err)
	}
}

func TestSMSValidityQueueRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldHold, oldDefault, oldPolicy, oldWebhook, oldDelay := config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldHold, oldDefault, oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.TwilioWebhookURL, config.TwilioCallbackDelay = 0, 0, "", 0
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			type event struct{ status, code string }
			events := make(chan event, 8)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- event{r.FormValue("MessageStatus"), r.FormValue("ErrorCode")}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			if mode != "standalone" {
				setScopedPolicy(t, f.env, receiver.URL+"/status")
			}
			form := func() url.Values {
				return url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic queue"}, "StatusCallback": {receiver.URL + "/status"}}
			}
			create := func(values url.Values) string {
				t.Helper()
				w := requestScalarSMS(f, values, nil, f.writer)
				var result twilioMessageResponse
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.SID == "" || result.NumSegments != "0" {
					t.Fatalf("queue create returned %d: %s", w.Code, w.Body.String())
				}
				return result.SID
			}
			waitState := func(id, want string) storage.SMSMessage {
				t.Helper()
				deadline := time.Now().Add(6 * time.Second)
				for time.Now().Before(deadline) {
					message, err := storage.GetSMS(id)
					if err == nil && message.Queue != nil && message.Queue.State == want {
						return message
					}
					time.Sleep(20 * time.Millisecond)
				}
				message, err := storage.GetSMS(id)
				t.Fatalf("queue did not reach %s: %#v %v", want, message.Queue, err)
				return storage.SMSMessage{}
			}
			waitEvents := func(wants ...event) {
				t.Helper()
				for _, want := range wants {
					select {
					case got := <-events:
						if got != want {
							t.Fatalf("callback %#v, want %#v", got, want)
						}
					case <-time.After(6 * time.Second):
						t.Fatal("callback did not arrive")
					}
				}
			}
			setQueueScenario(t, db, f, 2, 1)
			expiredID := create(form()) // local default exercises unchanged applications
			if msg := waitState(expiredID, "queued"); msg.Queue.ValiditySeconds != 1 {
				t.Fatal("default validity not snapshotted")
			}
			setQueueScenario(t, db, f, 0, 1) // does not change the already accepted hold
			select {
			case <-events:
				t.Fatal("callback was sent while queue was held")
			case <-time.After(100 * time.Millisecond):
			}
			storage.Close()
			time.Sleep(1100 * time.Millisecond)
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			StartScheduledSMSWorker()
			StartScopedCallbackWorker()
			message := waitState(expiredID, "expired")
			if message.Queue.ErrorCode != 30036 || message.Queue.Deadline == nil || message.Queue.ResolvedAt == nil || message.Queue.ResolvedAt.Before(*message.Queue.Deadline) {
				t.Fatal("expired queue has inconsistent persisted outcome")
			}
			waitEvents(event{"queued", ""}, event{"failed", "30036"})
			w := fetchSMSBodyForLimitTest(f, expiredID, f.viewer)
			var expired twilioMessageResponse
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &expired) != nil || expired.Status != "failed" || expired.ErrorCode != float64(30036) || expired.DateSent != nil || expired.NumSegments != "0" {
				t.Fatalf("fetch did not show expiry: %d", w.Code)
			}
			list := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].Status != "failed" || page.Messages[0].ErrorCode != float64(30036) || page.Messages[0].DateSent != nil || page.Messages[0].NumSegments != "0" {
				t.Fatal("list did not show the same expiry")
			}
			valid := form()
			valid.Set("ValidityPeriod", "5") // explicit value overrides default 1
			goodID := create(valid)
			message = waitState(goodID, "handed_off")
			if message.Queue.ValiditySeconds != 5 || message.Queue.ResolvedAt == nil || !message.Queue.ResolvedAt.Before(*message.Queue.Deadline) {
				t.Fatal("explicit validity did not govern the handoff")
			}
			waitEvents(event{"queued", ""}, event{"sent", ""}, event{"delivered", ""})
			if mode != "standalone" {
				waitForScopedCallbacks(t)
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("queue crossed environments")
				}
			}
			select {
			case got := <-events:
				t.Fatalf("unexpected callback %#v", got)
			case <-time.After(100 * time.Millisecond):
			}
		})
	}
}

func TestSMSValidityRejectsUnsupportedBodyFormats(t *testing.T) {
	f := newSMSListFixture(t, "standalone")
	for _, contentType := range []string{"application/json", "multipart/form-data; boundary=synthetic", "text/plain"} {
		r := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json?From=a&To=b&Body=c", strings.NewReader(`{"ValidityPeriod":1}`))
		r.Header.Set("Content-Type", contentType)
		r.SetBasicAuth("ACsynthetic", f.writer)
		r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		if w.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("%s returned %d", contentType, w.Code)
		}
	}
	if stats, err := storage.GetSMSMailboxStats(); err != nil || stats.Total != 0 {
		t.Fatal("unsupported body created capture")
	}
}

func TestSMSValidityZeroHoldHandoffAndRecovery(t *testing.T) {
	oldHold, oldDefault, oldWebhook, oldDelay := config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.TwilioWebhookURL, config.TwilioCallbackDelay
	t.Cleanup(func() {
		config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldHold, oldDefault, oldWebhook, oldDelay
	})
	f := newSMSListFixture(t, "standalone")
	config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.TwilioWebhookURL, config.TwilioCallbackDelay = 0, 0, "", 0
	StartScheduledSMSWorker()
	form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic zero hold"}, "ValidityPeriod": {"1"}}
	for range 20 {
		response := requestScalarSMS(f, form, nil, f.writer)
		var result twilioMessageResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &result) != nil {
			t.Fatalf("create returned %d", response.Code)
		}
		message, err := storage.GetSMS(result.SID)
		if err != nil || message.Queue == nil || message.Queue.State != "handed_off" || message.Queue.EnteredAt == nil || message.Queue.ResolvedAt == nil || !message.Queue.EnteredAt.Equal(*message.Queue.ResolvedAt) {
			t.Fatal("zero hold did not atomically hand off")
		}
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- r.FormValue("MessageStatus")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	form.Set("StatusCallback", receiver.URL+"/status")
	response := requestScalarSMS(f, form, nil, f.writer)
	var result twilioMessageResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatal("zero-hold callback capture failed")
	}
	message, err := storage.GetSMS(result.SID)
	if err != nil || message.Queue == nil || message.Queue.State != "handed_off" {
		t.Fatal("zero hold waited for worker")
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	StartScheduledSMSWorker()
	for _, want := range []string{"queued", "sent", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("callback %s, want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("durable callback did not recover")
		}
	}
}

func TestSMSValidityScheduledReleaseAndRevocation(t *testing.T) {
	oldHold, oldDefault, oldPolicy, oldWebhook, oldDelay := config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
	t.Cleanup(func() {
		config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldHold, oldDefault, oldPolicy, oldWebhook, oldDelay
	})
	f := newSMSListFixture(t, "local")
	config.SMSQueueHold, config.SMSDefaultValiditySeconds, config.TwilioWebhookURL, config.TwilioCallbackDelay = 0, 0, "", 0
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	setQueueScenario(t, db, f, 2, 1)
	events := make(chan string, 8)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- r.FormValue("MessageStatus")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, f.env, receiver.URL+"/status")
	base := func(scheduled bool) url.Values {
		form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic schedule"}, "StatusCallback": {receiver.URL + "/status"}}
		if scheduled {
			form.Set("MessagingServiceSid", "MG0123456789abcdef0123456789abcdef")
			form.Set("ScheduleType", "fixed")
			form.Set("SendAt", time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339))
		}
		return form
	}
	create := func(scheduled bool) string {
		t.Helper()
		response := requestScalarSMS(f, base(scheduled), nil, f.writer)
		var result twilioMessageResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.SID == "" {
			t.Fatalf("capture returned %d: %s", response.Code, response.Body.String())
		}
		return result.SID
	}
	scheduledID := create(true)
	message, err := storage.GetSMS(scheduledID)
	if err != nil || message.Queue == nil || message.Queue.State != "pending" || message.Queue.Deadline != nil {
		t.Fatal("scheduled waiting incorrectly started queue time")
	}
	// Move only the disposable fixture's due time into the past to simulate a delayed release.
	past := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, scheduledID); err != nil {
		t.Fatal(err)
	}
	StartScheduledSMSWorker()
	StartScopedCallbackWorker()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		message, err = storage.GetSMS(scheduledID)
		if err == nil && message.Queue != nil && message.Queue.State == "queued" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || message.Queue == nil || message.Queue.State != "queued" || message.Queue.EnteredAt == nil || time.Since(*message.Queue.EnteredAt) > time.Second {
		t.Fatal("queue clock did not start at actual scheduled release")
	}
	select {
	case <-events:
		t.Fatal("callback sent before queue decision")
	default:
	}
	for time.Now().Before(deadline) {
		message, err = storage.GetSMS(scheduledID)
		if err == nil && message.Queue != nil && message.Queue.State == "expired" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || message.Queue == nil || message.Queue.State != "expired" || message.Queue.ErrorCode != 30036 {
		t.Fatal("scheduled queue did not expire")
	}
	for _, want := range []string{"queued", "failed"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("callback %s, want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("callback did not arrive")
		}
	}
	waitForScopedCallbacks(t)
	canceledID := create(true)
	if response := updateSMSRequest("ACsynthetic", canceledID, f.writer, f.env, "Status=canceled"); response.Code != http.StatusOK {
		t.Fatalf("cancel returned %d", response.Code)
	}
	canceled, err := storage.GetSMS(canceledID)
	if err != nil || canceled.Queue == nil || canceled.Queue.State != "canceled" || canceled.Queue.Deadline != nil {
		t.Fatal("cancellation did not preserve pending queue state")
	}
	select {
	case got := <-events:
		if got != "canceled" {
			t.Fatalf("callback %s, want canceled", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel callback did not arrive")
	}
	waitForScopedCallbacks(t)

	// Revoking a credential stops a not-yet-released schedule, while an already
	// captured immediate message and an already-released schedule still resolve
	// locally, while their scoped callbacks stop.
	pendingID, immediateID, releasedID := create(true), create(false), create(true)
	past = time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, releasedID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		released, err := storage.GetSMS(releasedID)
		if err == nil && released.Queue != nil && released.Queue.State == "queued" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	released, err := storage.GetSMS(releasedID)
	if err != nil || released.Queue == nil || released.Queue.State != "queued" {
		t.Fatal("schedule was not released before revocation")
	}
	var tokenID string
	if err := db.QueryRow(`SELECT ID FROM service_tokens WHERE EnvironmentID = ? AND Role = 'developer' LIMIT 1`, f.env).Scan(&tokenID); err != nil {
		t.Fatal(err)
	}
	if err := storage.RevokeServiceToken(context.Background(), f.env, tokenID); err != nil {
		t.Fatal(err)
	}
	past = time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, pendingID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		pending, pe := storage.GetSMS(pendingID)
		immediate, ie := storage.GetSMS(immediateID)
		released, re := storage.GetSMS(releasedID)
		if pe == nil && ie == nil && re == nil && pending.Queue != nil && pending.Queue.State == "stopped" && immediate.Queue != nil && immediate.Queue.State == "expired" && released.Queue != nil && released.Queue.State == "expired" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	pending, pe := storage.GetSMS(pendingID)
	immediate, ie := storage.GetSMS(immediateID)
	released, re := storage.GetSMS(releasedID)
	if pe != nil || ie != nil || re != nil || pending.Queue == nil || pending.Queue.State != "stopped" || immediate.Queue == nil || immediate.Queue.State != "expired" || released.Queue == nil || released.Queue.State != "expired" {
		t.Fatal("credential revocation did not preserve schedule and capture semantics")
	}
	time.Sleep(1200 * time.Millisecond)
	select {
	case got := <-events:
		t.Fatalf("revoked credential sent callback %s", got)
	default:
	}
}
