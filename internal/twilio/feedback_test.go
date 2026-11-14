package twilio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func smsFeedbackRequest(account, id, credential, environment, form string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if credential != "" {
		r.SetBasicAuth(account, credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": id})
	w := httptest.NewRecorder()
	CreateMessageFeedback(w, r)
	return w
}

func TestSMSFeedbackWithScopedCallback(t *testing.T) {
	oldDB, oldTenant := config.Database, config.TenantID
	config.Database, config.TenantID = filepath.Join(t.TempDir(), "feedback-callback.db"), ""
	t.Cleanup(func() { config.Database, config.TenantID = oldDB, oldTenant })
	secret, _ := scopedCallbackSetup(t, false)
	statuses := make(chan string, 3)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || !validSignature(r, secret) {
			t.Error("callback signature was invalid")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		statuses <- r.FormValue("MessageStatus")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := makeRequest(t, "ACsynthetic", url.Values{
		"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic code 123456"},
		"StatusCallback": {receiver.URL + "/status"}, "ProvideFeedback": {"true"},
	}, secret)
	var captured twilioMessageResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &captured) != nil || captured.SID == "" {
		t.Fatalf("capture with callback returned %d", response.Code)
	}
	for _, want := range []string{"queued", "sent", "delivered"} {
		select {
		case got := <-statuses:
			if got != want {
				t.Fatalf("callback = %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("status callback did not arrive")
		}
	}
	message, err := storage.GetSMS(captured.SID)
	if err != nil || message.Feedback != "unconfirmed" {
		t.Fatal("feedback opt-in was lost while storing callback")
	}
	if w := smsFeedbackRequest("ACsynthetic", captured.SID, secret, "", "Outcome=confirmed"); w.Code != http.StatusCreated {
		t.Fatalf("feedback after callback returned %d", w.Code)
	}
}

func createFeedbackSMS(t *testing.T, f smsListFixture, account string, feedback []string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"From": {"+15550001111"}, "To": {"+15550002222"}, "Body": {"Synthetic code 123456"}}
	if feedback != nil {
		form["ProvideFeedback"] = feedback
	}
	r := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/"+account+"/Messages.json", strings.NewReader(form.Encode()))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if f.writer != "" {
		r.SetBasicAuth(account, f.writer)
	}
	if f.env != "" {
		r.Header.Set("X-DevLab-Environment", f.env)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account})
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	return w
}

func TestSMSFeedbackWorkflow(t *testing.T) {
	oldCallback := config.TwilioWebhookURL
	config.TwilioWebhookURL = ""
	t.Cleanup(func() { config.TwilioWebhookURL = oldCallback })
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			for _, invalid := range [][]string{{""}, {"yes"}, {"true", "false"}} {
				if w := createFeedbackSMS(t, f, account, invalid); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid opt-in returned %d", w.Code)
				}
			}
			for _, disabled := range [][]string{nil, {"false"}} {
				w := createFeedbackSMS(t, f, account, disabled)
				var response twilioMessageResponse
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &response) != nil {
					t.Fatalf("ordinary capture returned %d", w.Code)
				}
				if w := smsFeedbackRequest(account, response.SID, f.writer, f.env, "Outcome=confirmed"); w.Code != http.StatusNotFound {
					t.Fatalf("feedback without opt-in returned %d", w.Code)
				}
			}
			w := createFeedbackSMS(t, f, account, []string{"true"})
			var captured twilioMessageResponse
			if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &captured) != nil || captured.SID == "" {
				t.Fatalf("opt-in capture returned %d", w.Code)
			}
			message, err := storage.GetSMS(captured.SID)
			if err != nil || message.Feedback != "unconfirmed" || message.FeedbackConfirmedAt != 0 {
				t.Fatalf("unconfirmed feedback not stored: %v", err)
			}
			for _, invalid := range []string{"", "Outcome=unconfirmed", "Outcome=confirmed&Outcome=confirmed", "Outcome=confirmed&extra=1"} {
				if w := smsFeedbackRequest(account, captured.SID, f.writer, f.env, invalid); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid feedback returned %d", w.Code)
				}
			}
			if w := smsFeedbackRequest("ACother", captured.SID, f.writer, f.env, "Outcome=confirmed"); w.Code != http.StatusNotFound {
				t.Fatalf("other account returned %d", w.Code)
			}
			switch mode {
			case "open":
				if w := smsFeedbackRequest(account, captured.SID, "", f.other, "Outcome=confirmed"); w.Code != http.StatusNotFound {
					t.Fatalf("other environment returned %d", w.Code)
				}
			case "local":
				if w := smsFeedbackRequest(account, captured.SID, f.viewer, f.env, "Outcome=confirmed"); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer feedback returned %d", w.Code)
				}
				_, foreign, err := storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if w := smsFeedbackRequest(account, captured.SID, foreign, f.env, "Outcome=confirmed"); w.Code != http.StatusNotFound {
					t.Fatalf("foreign writer returned %d", w.Code)
				}
				revoked, secret, err := storage.IssueServiceToken(context.Background(), f.env, "revoked writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if err := storage.RevokeServiceToken(context.Background(), f.env, revoked.ID); err != nil {
					t.Fatal(err)
				}
				if w := smsFeedbackRequest(account, captured.SID, secret, f.env, "Outcome=confirmed"); w.Code != http.StatusUnauthorized {
					t.Fatalf("revoked writer returned %d", w.Code)
				}
			case "standalone":
				if w := smsFeedbackRequest(account, captured.SID, "wrong", "", "Outcome=confirmed"); w.Code != http.StatusForbidden {
					t.Fatalf("invalid credential returned %d", w.Code)
				}
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_feedback BEFORE UPDATE OF FeedbackConfirmedAt ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := smsFeedbackRequest(account, captured.SID, f.writer, f.env, "Outcome=confirmed"); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "synthetic failure") {
				t.Fatal("failed feedback update leaked its error or reported success")
			}
			message, err = storage.GetSMS(captured.SID)
			if err != nil || message.Feedback != "unconfirmed" {
				t.Fatal("failed feedback update changed the record")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_feedback`); err != nil {
				t.Fatal(err)
			}
			w = smsFeedbackRequest(account, captured.SID, f.writer, f.env, "Outcome=confirmed")
			// JSON field names use snake_case, so check their wire values directly.
			var wire map[string]any
			if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" ||
				json.Unmarshal(w.Body.Bytes(), &wire) != nil || wire["account_sid"] != account || wire["message_sid"] != captured.SID || wire["outcome"] != "confirmed" {
				t.Fatalf("feedback response returned %d", w.Code)
			}
			created, ok := wire["date_created"].(string)
			if !ok || wire["date_updated"] != created {
				t.Fatal("feedback response omitted its timestamp")
			}
			if _, err := time.Parse(time.RFC1123Z, created); err != nil {
				t.Fatalf("invalid feedback date: %v", err)
			}
			message, err = storage.GetSMS(captured.SID)
			if err != nil || message.Feedback != "confirmed" || message.FeedbackConfirmedAt <= 0 || !strings.Contains(message.Body, "123456") {
				t.Fatal("confirmation did not preserve the message")
			}
			again := smsFeedbackRequest(account, captured.SID, f.writer, f.env, "Outcome=confirmed")
			var repeat map[string]any
			if again.Code != http.StatusCreated || json.Unmarshal(again.Body.Bytes(), &repeat) != nil || repeat["date_created"] != created {
				t.Fatal("repeated confirmation changed the first confirmation time")
			}
			if w := updateSMSRequest(account, captured.SID, f.writer, f.env, "Body="); w.Code != http.StatusOK {
				t.Fatalf("body redaction returned %d", w.Code)
			}
			message, err = storage.GetSMS(captured.SID)
			if err != nil || message.Body != "" || message.Feedback != "confirmed" {
				t.Fatal("body redaction did not retain feedback")
			}
		})
	}
}

func TestSMSFeedbackStandaloneWithoutAuthentication(t *testing.T) {
	f := newSMSListFixture(t, "standalone")
	oldCallback := config.TwilioWebhookURL
	t.Cleanup(func() { config.TwilioWebhookURL = oldCallback })
	config.TwilioAuthToken = ""
	config.TwilioWebhookURL = ""
	f.writer = ""
	w := createFeedbackSMS(t, f, "ACsynthetic", []string{"true"})
	var captured twilioMessageResponse
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &captured) != nil || captured.SID == "" {
		t.Fatalf("unauthenticated standalone capture returned %d", w.Code)
	}
	if w := smsFeedbackRequest("ACsynthetic", captured.SID, "", "", "Outcome=confirmed"); w.Code != http.StatusCreated {
		t.Fatalf("unauthenticated standalone feedback returned %d", w.Code)
	}
}
