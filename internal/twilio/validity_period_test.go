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
)

func TestSMSCreateValidityPeriod(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
			events := make(chan string, 16)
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
				form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic validity check"}, "StatusCallback": {target}}
				if scheduled {
					form.Set("MessagingServiceSid", "MG0123456789abcdef0123456789abcdef")
					form.Set("ScheduleType", "fixed")
					form.Set("SendAt", time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339))
				}
				return form
			}
			cases := []struct {
				name        string
				form, query url.Values
				code        int
				message     string
			}{
				{"valid_lower", url.Values{"ValidityPeriod": {"1"}}, nil, 400, "not supported"},
				{"valid_upper", url.Values{"ValidityPeriod": {"36000"}}, nil, 400, "not supported"},
				{"valid_leading_zero", url.Values{"ValidityPeriod": {"00060"}}, nil, 400, "not supported"},
				{"valid_query", nil, url.Values{"ValidityPeriod": {"60"}}, 400, "not supported"},
				{"zero", url.Values{"ValidityPeriod": {"0"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"too_large", url.Values{"ValidityPeriod": {"36001"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"empty", url.Values{"ValidityPeriod": {""}}, nil, 21624, "Invalid ValidityPeriod"},
				{"negative", url.Values{"ValidityPeriod": {"-1"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"plus_sign", url.Values{"ValidityPeriod": {"+1"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"decimal", url.Values{"ValidityPeriod": {"1.0"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"nonnumeric", url.Values{"ValidityPeriod": {"synthetic-private-input"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"whitespace", url.Values{"ValidityPeriod": {" 1"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"overflow", url.Values{"ValidityPeriod": {"99999999999999999999999999999999"}}, nil, 21624, "Invalid ValidityPeriod"},
				{"duplicate", url.Values{"ValidityPeriod": {"60", "60"}}, nil, 400, "Invalid ValidityPeriod"},
				{"conflicting", url.Values{"ValidityPeriod": {"60", "30"}}, nil, 400, "Invalid ValidityPeriod"},
				{"query_and_form", url.Values{"ValidityPeriod": {"60"}}, url.Values{"ValidityPeriod": {"30"}}, 400, "Invalid ValidityPeriod"},
				{"wrong_case", url.Values{"validityperiod": {"60"}}, nil, 400, "Invalid ValidityPeriod"},
				{"mixed_case", url.Values{"ValidityPeriod": {"60"}, "validityperiod": {"60"}}, nil, 400, "Invalid ValidityPeriod"},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					for _, scheduled := range []bool{false, true} {
						form := base(scheduled)
						for name, values := range tc.form {
							form[name] = values
						}
						response := requestScalarSMS(f, form, tc.query, f.writer)
						var result struct {
							Code    int    `json:"code"`
							Message string `json:"message"`
						}
						if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Code != tc.code || !strings.Contains(result.Message, tc.message) {
							t.Fatalf("scheduled=%t: got HTTP %d and code %d; want 400 and code %d with %q", scheduled, response.Code, result.Code, tc.code, tc.message)
						}
						if strings.Contains(response.Body.String(), "synthetic-private-input") || strings.Contains(response.Body.String(), "Synthetic validity check") || f.writer != "" && strings.Contains(response.Body.String(), f.writer) {
							t.Fatal("rejection exposed submitted content or credentials")
						}
					}
				})
			}
			if stats, err := storage.GetSMSMailboxStats(); err != nil || stats.Total != 0 {
				t.Fatal("rejected requests created a capture or scheduled message")
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if mode != "standalone" {
				var jobs int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("rejected requests created callback work")
				}
			}
			select {
			case <-events:
				t.Fatal("rejected request sent a callback")
			case <-time.After(100 * time.Millisecond):
			}
			if mode == "local" {
				response := requestScalarSMS(f, url.Values{"ValidityPeriod": {"60"}}, nil, f.viewer)
				if response.Code != http.StatusUnauthorized {
					t.Fatal("viewer bypassed authorization")
				}
			}
			if mode == "standalone" {
				response := requestScalarSMS(f, url.Values{"ValidityPeriod": {"60"}}, nil, "synthetic-wrong-token")
				if response.Code != http.StatusForbidden {
					t.Fatal("invalid credential bypassed authorization")
				}
			}
			if mode != "standalone" {
				policy := config.ScopedCallbackPolicyFile
				config.ScopedCallbackPolicyFile = policy + ".missing"
				unsupported := base(false)
				unsupported.Set("ValidityPeriod", "60")
				response := requestScalarSMS(f, unsupported, nil, f.writer)
				config.ScopedCallbackPolicyFile = policy
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "not supported") {
					t.Fatal("unsupported option reached unavailable callback policy")
				}
			}
			if _, err := db.Exec(`CREATE TRIGGER reject_validity_sms BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-storage-failure'); END`); err != nil {
				t.Fatal(err)
			}
			unsupported := base(false)
			unsupported.Set("ValidityPeriod", "60")
			if response := requestScalarSMS(f, unsupported, nil, f.writer); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "not supported") {
				t.Fatal("unsupported option reached unavailable storage")
			}
			failed := requestScalarSMS(f, base(false), nil, f.writer)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-storage-failure") {
				t.Fatal("storage failure was not handled safely")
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
			select {
			case <-events:
				t.Fatal("storage failure sent a callback")
			case <-time.After(100 * time.Millisecond):
			}
			if _, err := db.Exec(`DROP TRIGGER reject_validity_sms`); err != nil {
				t.Fatal(err)
			}
			response := requestScalarSMS(f, base(false), nil, f.writer)
			var created twilioMessageResponse
			if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.SID == "" {
				t.Fatal("valid request without option did not recover")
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
			scheduled := requestScalarSMS(f, base(true), nil, f.writer)
			var pending twilioMessageResponse
			if scheduled.Code != http.StatusCreated || json.Unmarshal(scheduled.Body.Bytes(), &pending) != nil || pending.Status != "scheduled" {
				t.Fatal("valid scheduled request without option did not recover")
			}
		})
	}
}
