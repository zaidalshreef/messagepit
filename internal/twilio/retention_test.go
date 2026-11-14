package twilio

import (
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

func TestSMSCreateRejectsUnsupportedRetention(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			for _, option := range []struct{ field, value string }{{"ContentRetention", "discard"}, {"AddressRetention", "obfuscate"}} {
				response := createSMSBodyForLimitTest(f, "Synthetic private content", f.writer, url.Values{option.field: {option.value}})
				if response.Code != http.StatusBadRequest {
					var created twilioMessageResponse
					leaked := false
					if json.Unmarshal(response.Body.Bytes(), &created) == nil && created.SID != "" {
						message, err := storage.GetSMS(created.SID)
						leaked = err == nil && message.Body == "Synthetic private content" && message.To == "+15552223333"
					}
					t.Errorf("%s=%s returned HTTP %d instead of 400; unredacted capture stored: %t", option.field, option.value, response.Code, leaked)
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Errorf("retention-rejected requests left %d captures: %v", stats.Total, err)
			}
		})
	}
}

func TestSMSCreateRetentionValuesAndScope(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			private := "Synthetic private content"
			valid := []url.Values{nil, {"ContentRetention": {"retain"}}, {"AddressRetention": {"retain"}}, {"ContentRetention": {"retain"}, "AddressRetention": {"retain"}}}
			ids := map[string]bool{}
			for _, extra := range valid {
				response := createSMSBodyForLimitTest(f, private, f.writer, extra)
				var created twilioMessageResponse
				if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.Body != private || created.SID == "" {
					t.Fatalf("default or retain request returned %d", response.Code)
				}
				ids[created.SID] = true
				captured, err := storage.GetSMS(created.SID)
				if err != nil || captured.Body != private || captured.To != "+15552223333" {
					t.Fatal("retain request did not preserve capture")
				}
				if mode == "local" && fetchSMSBodyForLimitTest(f, created.SID, f.foreign).Code != http.StatusNotFound {
					t.Fatal("another environment could read retained message")
				}
			}
			for _, test := range []struct {
				field  string
				values []string
			}{
				{"ContentRetention", []string{""}}, {"AddressRetention", []string{""}},
				{"ContentRetention", []string{"DISCARD"}}, {"AddressRetention", []string{"retain", "obfuscate"}},
				{"ContentRetention", []string{"retain", "retain"}}, {"AddressRetention", []string{"private-invalid-marker"}},
				{"contentRetention", []string{"discard"}}, {"addressRetention", []string{"obfuscate"}},
				{"CONTENTRETENTION", []string{"retain"}},
			} {
				response := createSMSBodyForLimitTest(f, private, f.writer, url.Values{test.field: test.values})
				var result struct {
					Status  int    `json:"status"`
					Message string `json:"message"`
				}
				if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Status != 400 || !strings.Contains(strings.ToLower(result.Message), strings.ToLower(test.field)) || strings.Contains(response.Body.String(), private) || strings.Contains(response.Body.String(), "private-invalid-marker") {
					t.Fatalf("invalid %s returned %d", test.field, response.Code)
				}
			}
			// A parameter duplicated between the query and form must be rejected.
			payload := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {private}, "ContentRetention": {"discard"}}
			r := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json?ContentRetention=retain", strings.NewReader(payload.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.RemoteAddr = "127.0.0.1:1234"
			if f.writer != "" {
				r.SetBasicAuth("ACsynthetic", f.writer)
			}
			if f.env != "" {
				r.Header.Set("X-DevLab-Environment", f.env)
			}
			r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
			duplicate := httptest.NewRecorder()
			CreateMessage(duplicate, r)
			if duplicate.Code != http.StatusBadRequest {
				t.Fatal("query/form duplicate was accepted")
			}
			if mode == "local" && createSMSBodyForLimitTest(f, private, f.viewer, url.Values{"ContentRetention": {"discard"}}).Code != http.StatusUnauthorized {
				t.Fatal("viewer bypassed write authorization")
			}
			list := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil || len(page.Messages) != len(ids) {
				t.Fatalf("unexpected retained capture list: %d", list.Code)
			}
			for _, message := range page.Messages {
				if !ids[message.SID] || message.Body != private {
					t.Fatal("capture list changed retention behavior")
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != uint64(len(ids)) {
				t.Fatal("invalid retention request created a capture")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("captures crossed environments")
				}
			}
		})
	}
}

func TestSMSCreateRetentionFailureAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL = ""
			config.TwilioCallbackDelay = 0
			events := make(chan string, 4)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- r.FormValue("MessageStatus")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target := receiver.URL + "/status"
			if mode != "standalone" {
				setScopedPolicy(t, f.env, target)
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_sms_retention BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-database-private-marker'); END`); err != nil {
				t.Fatal(err)
			}
			blocked := createSMSBodyForLimitTest(f, "private", f.writer, url.Values{"StatusCallback": {target}, "ContentRetention": {"discard"}})
			if blocked.Code != http.StatusBadRequest || !strings.Contains(blocked.Body.String(), "ContentRetention=discard is not supported") {
				t.Fatalf("unsupported retention returned %d", blocked.Code)
			}
			form := url.Values{"StatusCallback": {target}, "ContentRetention": {"retain"}, "AddressRetention": {"retain"}}
			failed := createSMSBodyForLimitTest(f, "private", f.writer, form)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-database-private-marker") {
				t.Fatalf("storage failure returned %d", failed.Code)
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("rejected or failed request was captured")
			}
			if mode != "standalone" {
				var jobs int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("failed request left callback work")
				}
			}
			select {
			case <-events:
				t.Fatal("rejected or failed request sent a callback")
			default:
			}
			if _, err := db.Exec(`DROP TRIGGER reject_sms_retention`); err != nil {
				t.Fatal(err)
			}
			recovered := createSMSBodyForLimitTest(f, "private", f.writer, form)
			if recovered.Code != http.StatusCreated {
				t.Fatalf("valid retain request did not recover: %d", recovered.Code)
			}
			for _, want := range []string{"queued", "sent", "delivered"} {
				select {
				case got := <-events:
					if got != want {
						t.Fatalf("callback %s, want %s", got, want)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("missing %s callback", want)
				}
			}
			if mode != "standalone" {
				waitForScopedCallbacks(t)
			}
		})
	}
}
