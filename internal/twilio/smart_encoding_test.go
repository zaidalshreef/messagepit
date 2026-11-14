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

func TestSmartEncodingRequest(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			body := "“" + strings.Repeat("a", 100) + "”"
			for _, test := range []struct {
				name string
				form url.Values
			}{
				{"enabled", url.Values{"SmartEncoded": {"true"}}},
				{"enabled uppercase", url.Values{"SmartEncoded": {"TRUE"}}},
				{"enabled with service", url.Values{"SmartEncoded": {"true"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}}},
				{"enabled with media", url.Values{"SmartEncoded": {"true"}, "MediaUrl": {"https://example.test/synthetic"}}},
				{"empty", url.Values{"SmartEncoded": {""}}},
				{"invalid", url.Values{"SmartEncoded": {"private-invalid-marker"}}},
				{"conflicting values", url.Values{"SmartEncoded": {"false", "true"}}},
				{"repeated values", url.Values{"SmartEncoded": {"false", "false"}}},
				{"wrong field case", url.Values{"smartEncoded": {"true"}}},
				{"alternate field case", url.Values{"SMARTENCODED": {"false"}}},
				{"ambiguous field case", url.Values{"SmartEncoded": {"false"}, "smartEncoded": {"true"}}},
			} {
				response := createSMSBodyForLimitTest(f, body, f.writer, test.form)
				var result struct {
					Status  int    `json:"status"`
					Message string `json:"message"`
				}
				if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Status != http.StatusBadRequest || !strings.Contains(result.Message, "SmartEncoded") || strings.Contains(response.Body.String(), "private-invalid-marker") || strings.Contains(response.Body.String(), body) {
					t.Errorf("%s returned HTTP %d instead of a content-free 400", test.name, response.Code)
				}
			}
			payload := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {body}, "SmartEncoded": {"true"}}
			req := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json?SmartEncoded=false", strings.NewReader(payload.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.RemoteAddr = "127.0.0.1:1234"
			if f.writer != "" {
				req.SetBasicAuth("ACsynthetic", f.writer)
			}
			if f.env != "" {
				req.Header.Set("X-DevLab-Environment", f.env)
			}
			req = mux.SetURLVars(req, map[string]string{"AccountSid": "ACsynthetic"})
			duplicate := httptest.NewRecorder()
			CreateMessage(duplicate, req)
			if duplicate.Code != http.StatusBadRequest {
				t.Error("query/form duplicate was accepted")
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Errorf("rejected requests left %d captures: %v", stats.Total, err)
			}
			for _, extra := range []url.Values{nil, {"SmartEncoded": {"false"}}, {"SmartEncoded": {"FALSE"}}} {
				response := createSMSBodyForLimitTest(f, body, f.writer, extra)
				var created twilioMessageResponse
				if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.SID == "" || created.Body != body || created.NumSegments != "2" {
					t.Fatalf("omitted/false request did not retain the body and estimate: HTTP %d", response.Code)
				}
				captured, err := storage.GetSMS(created.SID)
				if err != nil || captured.Body != body {
					t.Fatal("capture did not preserve the original body")
				}
				if mode == "local" && fetchSMSBodyForLimitTest(f, created.SID, f.foreign).Code != http.StatusNotFound {
					t.Fatal("another environment could read the capture")
				}
			}
			if mode == "local" && createSMSBodyForLimitTest(f, body, f.viewer, url.Values{"SmartEncoded": {"true"}}).Code != http.StatusUnauthorized {
				t.Fatal("viewer bypassed write authorization")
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

func TestSmartEncodingRejectsBeforeCallback(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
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
			for _, option := range []string{"SmartEncoded", "SendAsMms"} {
				blocked := createSMSBodyForLimitTest(f, "Synthetic “message”", f.writer, url.Values{option: {"true"}, "StatusCallback": {target}})
				if blocked.Code != http.StatusBadRequest || !strings.Contains(blocked.Body.String(), option+"=true is not supported") {
					t.Fatalf("unsupported %s returned %d", option, blocked.Code)
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("unsupported option created a capture")
			}
			if mode != "standalone" {
				db := openFetchFixtureDB(t, config.Database, 5*time.Second)
				defer db.Close()
				var jobs int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("unsupported option created callback work")
				}
			}
			select {
			case <-events:
				t.Fatal("unsupported option sent a callback")
			case <-time.After(100 * time.Millisecond):
			}
			accepted := createSMSBodyForLimitTest(f, "Synthetic “message”", f.writer, url.Values{"SmartEncoded": {"false"}, "StatusCallback": {target}})
			if accepted.Code != http.StatusCreated {
				t.Fatalf("disabled encoding did not recover: %d", accepted.Code)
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
