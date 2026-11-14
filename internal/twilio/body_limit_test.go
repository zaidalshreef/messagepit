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

func createSMSBodyForLimitTest(f smsListFixture, body, credential string, extra url.Values) *httptest.ResponseRecorder {
	values := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {body}}
	for key, value := range extra {
		values[key] = value
	}
	req := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "127.0.0.1:1234"
	if credential != "" {
		req.SetBasicAuth("ACsynthetic", credential)
	}
	if f.env != "" {
		req.Header.Set("X-DevLab-Environment", f.env)
	}
	req = mux.SetURLVars(req, map[string]string{"AccountSid": "ACsynthetic"})
	response := httptest.NewRecorder()
	CreateMessage(response, req)
	return response
}

func TestTwilioMessageBodyLimit(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			valid := strings.Repeat("a", 1600)
			accepted := createSMSBodyForLimitTest(f, valid, f.writer, nil)
			var message struct {
				SID  string `json:"sid"`
				Body string `json:"body"`
			}
			if accepted.Code != http.StatusCreated || json.Unmarshal(accepted.Body.Bytes(), &message) != nil || message.SID == "" || message.Body != valid {
				t.Fatalf("1,600-character message was not captured: %d", accepted.Code)
			}
			captured, err := storage.GetSMS(message.SID)
			if err != nil || captured.Body != valid {
				t.Fatalf("valid body changed: %v", err)
			}
			rejected := createSMSBodyForLimitTest(f, strings.Repeat("a", 1601), f.writer, nil)
			var apiError struct {
				Status int `json:"status"`
				Code   int `json:"code"`
			}
			if rejected.Code != http.StatusBadRequest || json.Unmarshal(rejected.Body.Bytes(), &apiError) != nil || apiError.Status != 400 || apiError.Code != 21617 {
				t.Fatalf("1,601-character body returned HTTP %d, expected Twilio-shaped 400/21617", rejected.Code)
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 1 {
				t.Fatalf("rejected body changed capture count: %+v %v", stats, err)
			}
		})
	}
}

func fetchSMSBodyForLimitTest(f smsListFixture, id, credential string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/2010-04-01/Accounts/ACsynthetic/Messages/"+id+".json", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	if credential != "" {
		req.SetBasicAuth("ACsynthetic", credential)
	}
	if f.env != "" {
		req.Header.Set("X-DevLab-Environment", f.env)
	}
	req = mux.SetURLVars(req, map[string]string{"AccountSid": "ACsynthetic", "MessageSid": id})
	w := httptest.NewRecorder()
	FetchMessage(w, req)
	return w
}

func TestTwilioMessageBodyLimitUnicodeAndIsolation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			valid := []string{strings.Repeat("م", 1600), strings.Repeat("🙂", 1600), strings.Repeat("e\u0301", 800), "  \n" + strings.Repeat("x", 1595) + "  "}
			expected := make(map[string]string)
			for _, body := range valid {
				w := createSMSBodyForLimitTest(f, body, f.writer, nil)
				var created twilioMessageResponse
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.Body != body || created.SID == "" {
					t.Fatalf("valid unicode capture returned %d", w.Code)
				}
				expected[created.SID] = body
				fetched := fetchSMSBodyForLimitTest(f, created.SID, f.viewer)
				var got twilioMessageResponse
				if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &got) != nil || got.Body != body {
					t.Fatalf("fetch changed valid content: %d", fetched.Code)
				}
				if mode == "local" && fetchSMSBodyForLimitTest(f, created.SID, f.foreign).Code != http.StatusNotFound {
					t.Fatal("another environment could fetch the message")
				}
			}
			listed := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &page) != nil || len(page.Messages) != len(expected) {
				t.Fatalf("unexpected list: %d", listed.Code)
			}
			for _, message := range page.Messages {
				if expected[message.SID] != message.Body {
					t.Fatal("list lost or changed a captured body")
				}
			}
			for _, tc := range []struct {
				name, body string
				code       int
			}{
				{"arabic", strings.Repeat("م", 1601), 21617},
				{"supplementary", strings.Repeat("🙂", 1601), 21617},
				{"combining", strings.Repeat("e\u0301", 800) + "e", 21617},
				{"invalid UTF-8", string([]byte{0xff}), 30400},
			} {
				w := createSMSBodyForLimitTest(f, tc.body, f.writer, url.Values{"MediaUrl": {"https://example.test/synthetic"}, "ProvideFeedback": {"true"}})
				var result struct {
					Status int `json:"status"`
					Code   int `json:"code"`
				}
				if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Status != 400 || result.Code != tc.code {
					t.Fatalf("%s returned %d, expected 400/%d", tc.name, w.Code, tc.code)
				}
			}
			if mode == "local" && createSMSBodyForLimitTest(f, strings.Repeat("x", 1601), f.viewer, nil).Code != http.StatusUnauthorized {
				t.Fatal("viewer bypassed write authorization")
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != uint64(len(expected)) {
				t.Fatalf("rejected requests changed capture count: %+v %v", stats, err)
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("captures leaked into another environment")
				}
			}
		})
	}
}

func TestTwilioMessageBodyLimitStorageFailureAndCallback(t *testing.T) {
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
			if _, err := db.Exec(`CREATE TRIGGER reject_sms_body_limit BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-database-private-marker'); END`); err != nil {
				t.Fatal(err)
			}
			form := url.Values{"StatusCallback": {target}}
			invalid := createSMSBodyForLimitTest(f, strings.Repeat("x", 1601), f.writer, form)
			if invalid.Code != http.StatusBadRequest {
				t.Fatalf("invalid body reached storage: %d", invalid.Code)
			}
			failed := createSMSBodyForLimitTest(f, strings.Repeat("x", 1600), f.writer, form)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-database-private-marker") {
				t.Fatalf("storage failure was not safely reported: %d", failed.Code)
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
			if _, err := db.Exec(`DROP TRIGGER reject_sms_body_limit`); err != nil {
				t.Fatal(err)
			}
			recovered := createSMSBodyForLimitTest(f, strings.Repeat("x", 1600), f.writer, form)
			if recovered.Code != http.StatusCreated {
				t.Fatalf("valid request did not recover: %d", recovered.Code)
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
