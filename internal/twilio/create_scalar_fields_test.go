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

func requestScalarSMS(f smsListFixture, form, query url.Values, credential string) *httptest.ResponseRecorder {
	path := "/2010-04-01/Accounts/ACsynthetic/Messages.json"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "127.0.0.1:1234"
	if credential != "" {
		r.SetBasicAuth("ACsynthetic", credential)
	}
	if f.env != "" {
		r.Header.Set("X-DevLab-Environment", f.env)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	return w
}

func TestSMSCreateRejectsAmbiguousScalarFields(t *testing.T) {
	const service = "MG0123456789abcdef0123456789abcdef"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
			events := make(chan string, 128)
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
			base := func(scheduled bool) url.Values {
				form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic message"}, "StatusCallback": {target}}
				if scheduled {
					form.Set("MessagingServiceSid", service)
					form.Set("ScheduleType", "fixed")
					form.Set("SendAt", time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339))
				}
				return form
			}
			for _, scheduled := range []bool{false, true} {
				for _, field := range []string{"To", "From", "Body", "MessagingServiceSid"} {
					for _, variant := range []string{"same", "different", "case", "query"} {
						form := base(scheduled)
						if field == "MessagingServiceSid" {
							form.Set(field, service)
						}
						original := form.Get(field)
						other := "synthetic-private-alternative"
						query := url.Values{}
						switch variant {
						case "same":
							form.Add(field, original)
						case "different":
							form.Add(field, other)
						case "case":
							form.Set(strings.ToLower(field), other)
						case "query":
							query.Set(field, other)
						}
						response := requestScalarSMS(f, form, query, f.writer)
						if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), original) || strings.Contains(response.Body.String(), other) {
							t.Fatalf("%s/%s scheduled=%t returned %d or exposed input", field, variant, scheduled, response.Code)
						}
					}
				}
			}
			if mode == "local" && requestScalarSMS(f, base(false), nil, f.viewer).Code != http.StatusUnauthorized {
				t.Fatal("viewer submitted an SMS")
			}
			if mode == "standalone" && requestScalarSMS(f, base(false), nil, "synthetic-wrong-token").Code != http.StatusForbidden {
				t.Fatal("invalid credential submitted an SMS")
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("ambiguous request created a capture or scheduled message")
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if mode != "standalone" {
				var jobs int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("ambiguous request created callback work")
				}
			}
			if _, err := db.Exec(`CREATE TRIGGER reject_scalar_sms BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-storage-failure'); END`); err != nil {
				t.Fatal(err)
			}
			failed := requestScalarSMS(f, base(false), nil, f.writer)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-storage-failure") {
				t.Fatal("storage failure did not return a redacted error")
			}
			if stats, err := storage.GetSMSMailboxStats(); err != nil || stats.Total != 0 {
				t.Fatal("storage failure created a capture")
			}
			if mode != "standalone" {
				var jobs int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("storage failure created callback work")
				}
			}
			if _, err := db.Exec(`DROP TRIGGER reject_scalar_sms`); err != nil {
				t.Fatal(err)
			}
			select {
			case <-events:
				t.Fatal("rejected request or failed storage sent a callback")
			case <-time.After(100 * time.Millisecond):
			}
			valid := base(false)
			valid.Add("MediaUrl", "https://example.test/one")
			valid.Add("MediaUrl", "https://example.test/two")
			response := requestScalarSMS(f, valid, nil, f.writer)
			var created twilioMessageResponse
			if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.SID == "" || created.Body != "Synthetic message" || created.NumMedia != "2" {
				t.Fatal("valid repeated media did not recover")
			}
			captured, err := storage.GetSMS(created.SID)
			if err != nil || len(captured.MediaURLs) != 2 || captured.MediaURLs[0] != "https://example.test/one" || captured.MediaURLs[1] != "https://example.test/two" {
				t.Fatal("valid media URLs did not retain their order")
			}
			for _, want := range []string{"queued", "sent", "delivered"} {
				select {
				case got := <-events:
					if got != want {
						t.Fatalf("callback %q, want %q", got, want)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("valid callback did not arrive")
				}
			}
			if mode != "standalone" {
				waitForScopedCallbacks(t)
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("capture crossed environments")
				}
			}
			if mode == "local" && fetchSMSBodyForLimitTest(f, created.SID, f.foreign).Code != http.StatusNotFound {
				t.Fatal("another environment fetched the capture")
			}
			scheduled := requestScalarSMS(f, base(true), nil, f.writer)
			var pending twilioMessageResponse
			if scheduled.Code != http.StatusCreated || json.Unmarshal(scheduled.Body.Bytes(), &pending) != nil || pending.Status != "scheduled" {
				t.Fatal("valid scheduled request did not recover")
			}
			queryOnly := base(false)
			queryOnly.Del("To")
			queryOnly.Del("StatusCallback")
			if response := requestScalarSMS(f, queryOnly, url.Values{"To": {"+15552223333"}}, f.writer); response.Code != http.StatusCreated {
				t.Fatal("single query value stopped working")
			}
		})
	}
}
