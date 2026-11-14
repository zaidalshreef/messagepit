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

func createSMSWithAccountAuth(f smsListFixture, username, password string, provided, scheduled bool, callback string) *httptest.ResponseRecorder {
	const account = "ACsynthetic"
	values := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic account check"}}
	if callback != "" {
		values.Set("StatusCallback", callback)
	}
	if scheduled {
		values.Set("MessagingServiceSid", "MG0123456789abcdef0123456789abcdef")
		values.Set("ScheduleType", "fixed")
		values.Set("SendAt", time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339))
	}
	r := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/"+account+"/Messages.json", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "127.0.0.1:1234"
	if provided {
		r.SetBasicAuth(username, password)
	}
	if f.env != "" {
		r.Header.Set("X-DevLab-Environment", f.env)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account})
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	return w
}

func TestCreateSMSRequiresMatchingAccountWhenAuthenticated(t *testing.T) {
	for _, mode := range []string{"standalone", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
			events := make(chan string, 8)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- r.FormValue("MessageStatus")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target := receiver.URL + "/status"
			if mode == "local" {
				setScopedPolicy(t, f.env, target)
			}
			invalid := []struct {
				name, username, password string
				provided                 bool
			}{
				{"different account", "ACother", f.writer, true},
				{"empty account", "", f.writer, true},
				{"wrong token", "ACsynthetic", "synthetic-wrong-token", true},
				{"missing credentials", "", "", false},
			}
			if mode == "local" {
				invalid = append(invalid, struct {
					name, username, password string
					provided                 bool
				}{"viewer", "ACsynthetic", f.viewer, true})
			}
			wantStatus := http.StatusForbidden
			if mode == "local" {
				wantStatus = http.StatusUnauthorized
			}
			malformed := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("%"))
			malformed.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			malformed.RemoteAddr = "127.0.0.1:1234"
			malformed.SetBasicAuth("ACother", f.writer)
			malformed = mux.SetURLVars(malformed, map[string]string{"AccountSid": "ACsynthetic"})
			malformedResult := httptest.NewRecorder()
			CreateMessage(malformedResult, malformed)
			if malformedResult.Code != wantStatus {
				t.Fatalf("invalid account with malformed body returned %d", malformedResult.Code)
			}
			for _, scheduled := range []bool{false, true} {
				for _, tc := range invalid {
					response := createSMSWithAccountAuth(f, tc.username, tc.password, tc.provided, scheduled, target)
					if response.Code != wantStatus {
						t.Fatalf("%s scheduled=%t returned %d, want %d", tc.name, scheduled, response.Code, wantStatus)
					}
					if strings.Contains(response.Body.String(), f.writer) || strings.Contains(response.Body.String(), "Synthetic account check") {
						t.Fatal("rejection exposed message or credential")
					}
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("rejected requests created an SMS or scheduled record")
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_create_account BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-storage-failure'); END`); err != nil {
				t.Fatal(err)
			}
			failed := createSMSWithAccountAuth(f, "ACsynthetic", f.writer, true, false, target)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-storage-failure") {
				t.Fatal("storage failure did not return a redacted error")
			}
			if stats, err := storage.GetSMSMailboxStats(); err != nil || stats.Total != 0 {
				t.Fatal("failed storage left a capture")
			}
			if mode == "local" {
				var jobs int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
					t.Fatal("rejection or storage failure created callback work")
				}
			}
			if _, err := db.Exec(`DROP TRIGGER reject_create_account`); err != nil {
				t.Fatal(err)
			}
			select {
			case <-events:
				t.Fatal("rejected request sent a callback")
			case <-time.After(100 * time.Millisecond):
			}
			created := createSMSWithAccountAuth(f, "ACsynthetic", f.writer, true, false, target)
			var immediate twilioMessageResponse
			if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &immediate) != nil || immediate.AccountSID != "ACsynthetic" || immediate.SID == "" {
				t.Fatalf("valid immediate request did not recover: %d", created.Code)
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
			if mode == "local" {
				waitForScopedCallbacks(t)
				if fetchSMSBodyForLimitTest(f, immediate.SID, f.foreign).Code != http.StatusNotFound {
					t.Fatal("another environment fetched the message")
				}
			}
			scheduled := createSMSWithAccountAuth(f, "ACsynthetic", f.writer, true, true, target)
			var pending twilioMessageResponse
			if scheduled.Code != http.StatusCreated || json.Unmarshal(scheduled.Body.Bytes(), &pending) != nil || pending.Status != "scheduled" || pending.SID == "" {
				t.Fatalf("valid scheduled request did not recover: %d", scheduled.Code)
			}
			if got := fetchSMSBodyForLimitTest(f, pending.SID, f.viewer); got.Code != http.StatusOK {
				t.Fatalf("authorized fetch returned %d", got.Code)
			}
			otherAccount := f.request("ACother", "/2010-04-01/Accounts/ACother/Messages.json", f.viewer, f.env)
			if otherAccount.Code != http.StatusOK || strings.Contains(otherAccount.Body.String(), "Synthetic account check") {
				t.Fatal("another account listed the captures")
			}
		})
	}
}

func TestCreateSMSAllowsAnonymousModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open"} {
		t.Run(mode, func(t *testing.T) {
			oldWebhook := config.TwilioWebhookURL
			t.Cleanup(func() { config.TwilioWebhookURL = oldWebhook })
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL = ""
			config.TwilioAuthToken = ""
			if mode == "open" {
				config.TwilioAuthToken = "synthetic-signing-only-key"
			}
			for _, tc := range []struct {
				provided, scheduled bool
			}{{false, false}, {true, true}} {
				response := createSMSWithAccountAuth(f, "ACother", "synthetic-ignored", tc.provided, tc.scheduled, "")
				if response.Code != http.StatusCreated {
					t.Fatalf("anonymous mode returned %d", response.Code)
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 2 {
				t.Fatal("anonymous requests were not captured")
			}
			if mode == "open" {
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("anonymous request crossed environments")
				}
			}
		})
	}
}
