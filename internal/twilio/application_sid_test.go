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
	"github.com/gorilla/mux"
)

func TestSMSApplicationCallbackRequiresExplicitURL(t *testing.T) {
	const application = "AP00000000000000000000000000000001"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			for _, extra := range []url.Values{
				{"ApplicationSid": {application}},
				{"ApplicationSid": {application}, "StatusCallback": {""}},
				{"ApplicationSid": {application}, "StatusCallback": {"  "}},
			} {
				response := createSMSBodyForLimitTest(f, "synthetic", f.writer, extra)
				if response.Code != http.StatusBadRequest {
					t.Errorf("application-only callback returned HTTP %d instead of 400", response.Code)
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Errorf("application-only requests left %d captures: %v", stats.Total, err)
			}
		})
	}
}

func TestSMSApplicationCallbackPrecedenceAndValidation(t *testing.T) {
	const app = "AP00000000000000000000000000000001"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioCallbackDelay = 0
			type event struct {
				status, id string
				signed     bool
				simulation string
			}
			events := make(chan event, 8)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				signed := r.Header.Get("X-Twilio-Signature") == ""
				if f.writer != "" {
					signed = validSignature(r, f.writer)
				}
				events <- event{r.FormValue("MessageStatus"), r.FormValue("MessageSid"), signed, r.Header.Get("X-MIM-DevLab-Simulation")}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			fallbackHits := make(chan struct{}, 1)
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				select {
				case fallbackHits <- struct{}{}:
				default:
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer fallback.Close()
			target := receiver.URL + "/status"
			config.TwilioWebhookURL = fallback.URL + "/fallback"
			if mode != "standalone" {
				setScopedPolicy(t, f.env, target)
			}
			for _, tc := range []struct {
				name   string
				values url.Values
			}{
				{"missing callback", url.Values{"ApplicationSid": {app}}},
				{"repeated application", url.Values{"ApplicationSid": {app, app}, "StatusCallback": {target}}},
				{"repeated callback", url.Values{"StatusCallback": {target, target}}},
				{"repeated callback with application", url.Values{"ApplicationSid": {app}, "StatusCallback": {target, target}}},
				{"application casing", url.Values{"applicationSid": {app}, "StatusCallback": {target}}},
				{"callback casing", url.Values{"ApplicationSid": {app}, "statusCallback": {target}}},
				{"callback casing without application", url.Values{"statusCallback": {target}}},
			} {
				response := createSMSBodyForLimitTest(f, "synthetic", f.writer, tc.values)
				if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), target) || strings.Contains(response.Body.String(), app) {
					t.Fatalf("%s returned %d or leaked request data", tc.name, response.Code)
				}
			}
			// Check duplicates spanning query and form values as well.
			payload := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"synthetic"}, "ApplicationSid": {app}, "StatusCallback": {target}}
			r := httptest.NewRequest(http.MethodPost, "/?StatusCallback="+url.QueryEscape(target), strings.NewReader(payload.Encode()))
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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
			if mode == "local" && createSMSBodyForLimitTest(f, "synthetic", f.viewer, url.Values{"ApplicationSid": {app}}).Code != http.StatusUnauthorized {
				t.Fatal("viewer bypassed write authorization")
			}
			if mode != "standalone" {
				unapproved := createSMSBodyForLimitTest(f, "synthetic", f.writer, url.Values{"ApplicationSid": {app}, "StatusCallback": {receiver.URL + "/unapproved"}})
				if unapproved.Code != http.StatusForbidden {
					t.Fatalf("unapproved callback returned %d", unapproved.Code)
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("invalid request left a capture")
			}
			select {
			case <-events:
				t.Fatal("invalid request sent an explicit callback")
			default:
			}
			select {
			case <-fallbackHits:
				t.Fatal("invalid request sent a fallback callback")
			default:
			}
			database := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer database.Close()
			if _, err := database.Exec(`CREATE TRIGGER reject_app_callback BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-private-marker'); END`); err != nil {
				t.Fatal(err)
			}
			valid := url.Values{"ApplicationSid": {app}, "StatusCallback": {target}}
			failed := createSMSBodyForLimitTest(f, "synthetic", f.writer, valid)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-private-marker") {
				t.Fatalf("storage failure returned %d", failed.Code)
			}
			if mode != "standalone" {
				var jobs int
				if err := database.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("failed capture left a callback job")
				}
			}
			select {
			case <-events:
				t.Fatal("failed capture sent a callback")
			default:
			}
			if _, err := database.Exec(`DROP TRIGGER reject_app_callback`); err != nil {
				t.Fatal(err)
			}
			for _, values := range []url.Values{valid, {"StatusCallback": {target}}} {
				response := createSMSBodyForLimitTest(f, "synthetic", f.writer, values)
				var message twilioMessageResponse
				if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.SID == "" {
					t.Fatalf("valid callback request returned %d", response.Code)
				}
				for _, want := range []string{"queued", "sent", "delivered"} {
					select {
					case got := <-events:
						if got.status != want || got.id != message.SID || !got.signed || (mode != "standalone" && got.simulation != "true") {
							t.Fatalf("invalid %s callback", want)
						}
					case <-time.After(5 * time.Second):
						t.Fatalf("missing %s callback", want)
					}
				}
				if mode != "standalone" {
					waitForScopedCallbacks(t)
				}
				if mode == "local" && fetchSMSBodyForLimitTest(f, message.SID, f.foreign).Code != http.StatusNotFound {
					t.Fatal("another environment fetched the message")
				}
			}
			select {
			case <-fallbackHits:
				t.Fatal("explicit status URL did not override the global fallback")
			default:
			}
			// Empty application and callback values preserve the existing no-callback behavior.
			config.TwilioWebhookURL = ""
			empty := createSMSBodyForLimitTest(f, "synthetic", f.writer, url.Values{"ApplicationSid": {""}, "StatusCallback": {""}})
			if empty.Code != http.StatusCreated {
				t.Fatalf("empty optional fields returned %d", empty.Code)
			}
		})
	}
}

func TestSMSApplicationCallbackPreservesMissingPolicyBehavior(t *testing.T) {
	const app = "AP00000000000000000000000000000001"
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL
			t.Cleanup(func() { config.ScopedCallbackPolicyFile, config.TwilioWebhookURL = oldPolicy, oldWebhook })
			f := newSMSListFixture(t, mode)
			config.ScopedCallbackPolicyFile = ""
			config.TwilioWebhookURL = ""
			calls := make(chan struct{}, 1)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				select {
				case calls <- struct{}{}:
				default:
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			result := createSMSBodyForLimitTest(f, "synthetic", f.writer, url.Values{"ApplicationSid": {app}, "StatusCallback": {receiver.URL + "/status"}})
			var message twilioMessageResponse
			if result.Code != http.StatusCreated || json.Unmarshal(result.Body.Bytes(), &message) != nil || message.SID == "" {
				t.Fatalf("no-policy request returned %d", result.Code)
			}
			report, err := storage.ReadSMSCallbackReport(context.Background(), f.env, message.SID)
			if err != nil || report != nil {
				t.Fatal("no-policy request unexpectedly queued a callback")
			}
			select {
			case <-calls:
				t.Fatal("no-policy request sent a callback")
			default:
			}
		})
	}
}
