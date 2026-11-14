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

func checkSMSSenderResponse(t *testing.T, label string, response *httptest.ResponseRecorder, expected *string) string {
	t.Helper()
	if response.Code != http.StatusCreated && response.Code != http.StatusOK {
		t.Fatalf("%s returned HTTP %d", label, response.Code)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &fields); err != nil {
		t.Fatalf("%s returned invalid JSON", label)
	}
	raw, exists := fields["from"]
	var want []byte
	if expected == nil {
		want = []byte("null")
	} else {
		want, _ = json.Marshal(*expected)
	}
	if !exists || string(raw) != string(want) {
		t.Errorf("%s returned from=%s; want %s", label, raw, want)
	}
	var id string
	if err := json.Unmarshal(fields["sid"], &id); err != nil || id == "" {
		t.Fatalf("%s omitted the message ID", label)
	}
	return id
}

func TestSMSResponseSenderNullAndIsolation(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	const service = "MG0123456789abcdef0123456789abcdef"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			config.TwilioCallbackDelay = time.Hour
			body := strings.Repeat("a", 161)
			values := url.Values{"From": {""}, "MessagingServiceSid": {service}}
			id := checkSMSSenderResponse(t, "sender-less create", createSMSBodyForLimitTest(f, body, f.writer, values), nil)
			saved, err := storage.GetSMS(id)
			if err != nil || saved.From != "" || saved.Body != body {
				t.Fatal("stored sender or body changed")
			}
			checkSMSSenderResponse(t, "sender-less accepted fetch", fetchSMSBodyForLimitTest(f, id, f.viewer), nil)
			checkSMSSenderResponse(t, "sender-less update", updateSMSRequest("ACsynthetic", id, f.writer, f.env, "Body="), nil)
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, time.Now().Add(-4*time.Hour).UnixMilli(), id); err != nil {
				t.Fatal(err)
			}
			checkSMSSenderResponse(t, "sender-less simulated delivery", fetchSMSBodyForLimitTest(f, id, f.viewer), nil)
			if mode == "local" && fetchSMSBodyForLimitTest(f, id, f.foreign).Code != http.StatusNotFound {
				t.Fatal("another environment could read the capture")
			}
			explicit := "+15550001111"
			explicitID := checkSMSSenderResponse(t, "explicit create", createSMSBodyForLimitTest(f, "synthetic", f.writer, url.Values{"MessagingServiceSid": {service}}), &explicit)
			checkSMSSenderResponse(t, "explicit fetch", fetchSMSBodyForLimitTest(f, explicitID, f.viewer), &explicit)
			incoming := f.capture(t, f.env, "ACsynthetic", "incoming-sender", "recipient", "synthetic-incoming")
			if _, err := db.Exec(`UPDATE sms_mailbox SET Direction = 'inbound' WHERE ID = ?`, incoming); err != nil {
				t.Fatal(err)
			}
			sender := "incoming-sender"
			checkSMSSenderResponse(t, "incoming fetch", fetchSMSBodyForLimitTest(f, incoming, f.viewer), &sender)
			list := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
			var page struct {
				Messages []map[string]json.RawMessage `json:"messages"`
			}
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil || len(page.Messages) != 3 {
				t.Fatal("sender captures were not listed")
			}
			expected := map[string]string{id: "null", explicitID: `"+15550001111"`, incoming: `"incoming-sender"`}
			for _, message := range page.Messages {
				var sid string
				_ = json.Unmarshal(message["sid"], &sid)
				if want, ok := expected[sid]; !ok || string(message["from"]) != want {
					t.Errorf("listed sender mismatch for message %q", sid)
				}
			}
			var original string
			if err := db.QueryRow(`SELECT MediaURLs FROM sms_mailbox WHERE ID = ?`, id).Scan(&original); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = 'private-corrupt-marker' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			broken := fetchSMSBodyForLimitTest(f, id, f.viewer)
			if broken.Code != http.StatusInternalServerError || strings.Contains(broken.Body.String(), "private-corrupt-marker") {
				t.Fatal("corrupt metadata was exposed or not rejected")
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, original, id); err != nil {
				t.Fatal(err)
			}
			checkSMSSenderResponse(t, "recovered fetch", fetchSMSBodyForLimitTest(f, id, f.viewer), nil)
		})
	}
}
