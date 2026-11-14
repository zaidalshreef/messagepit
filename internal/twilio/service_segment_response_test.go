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
)

func checkServiceSegmentResponse(t *testing.T, label string, response *httptest.ResponseRecorder, status, segments string) twilioMessageResponse {
	t.Helper()
	var message twilioMessageResponse
	if (response.Code != http.StatusCreated && response.Code != http.StatusOK) || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.SID == "" {
		t.Fatalf("%s returned %d or invalid JSON", label, response.Code)
	}
	if message.Status != status || message.NumSegments != segments {
		t.Errorf("%s returned status %q and segments %q, want %q and %q", label, message.Status, message.NumSegments, status, segments)
	}
	return message
}

func TestSenderlessServiceSegmentTiming(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	const service = "MG0123456789abcdef0123456789abcdef"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			config.TwilioCallbackDelay = time.Hour
			body := strings.Repeat("a", 161)
			senderless := url.Values{"From": {""}, "MessagingServiceSid": {service}}
			created := checkServiceSegmentResponse(t, "senderless create", createSMSBodyForLimitTest(f, body, f.writer, senderless), "accepted", "0")
			if created.From != nil {
				t.Fatal("senderless create claimed a selected sender")
			}
			id := created.SID
			checkServiceSegmentResponse(t, "accepted fetch", fetchSMSBodyForLimitTest(f, id, f.viewer), "accepted", "0")
			list := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil || len(page.Messages) != 1 {
				t.Fatal("accepted message was not listed")
			}
			if page.Messages[0].NumSegments != "0" {
				t.Errorf("accepted list returned %q, want 0", page.Messages[0].NumSegments)
			}
			if mode == "local" && fetchSMSBodyForLimitTest(f, id, f.foreign).Code != http.StatusNotFound {
				t.Fatal("another environment accessed the message")
			}
			redacted := checkServiceSegmentResponse(t, "accepted redaction", updateSMSRequest("ACsynthetic", id, f.writer, f.env, "Body="), "accepted", "0")
			if redacted.Body != "" {
				t.Fatal("body update did not clear content")
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			setAge := func(id string, age time.Duration) {
				t.Helper()
				if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, time.Now().Add(-age).UnixMilli(), id); err != nil {
					t.Fatal(err)
				}
			}
			setAge(id, 90*time.Minute)
			checkServiceSegmentResponse(t, "queued fetch", fetchSMSBodyForLimitTest(f, id, f.viewer), "queued", "0")
			setAge(id, 150*time.Minute)
			sent := checkServiceSegmentResponse(t, "simulated sent fetch", fetchSMSBodyForLimitTest(f, id, f.viewer), "sent", "2")
			if sent.From != nil || sent.Body != "" {
				t.Fatal("simulated progress changed the selected sender or redaction")
			}
			setAge(id, 4*time.Hour)
			checkServiceSegmentResponse(t, "simulated delivered fetch", fetchSMSBodyForLimitTest(f, id, f.viewer), "delivered", "2")
			failure := url.Values{"From": {""}, "MessagingServiceSid": {service}, "To": {"+15005550010"}}
			failed := checkServiceSegmentResponse(t, "failure create", createSMSBodyForLimitTest(f, body, f.writer, failure), "accepted", "0")
			setAge(failed.SID, 4*time.Hour)
			checkServiceSegmentResponse(t, "terminal failure", fetchSMSBodyForLimitTest(f, failed.SID, f.viewer), "failed", "0")
			undelivered := url.Values{"From": {""}, "MessagingServiceSid": {service}, "To": {"+15005550011"}}
			dropped := checkServiceSegmentResponse(t, "undelivered create", createSMSBodyForLimitTest(f, body, f.writer, undelivered), "accepted", "0")
			setAge(dropped.SID, 4*time.Hour)
			checkServiceSegmentResponse(t, "simulated undelivered fetch", fetchSMSBodyForLimitTest(f, dropped.SID, f.viewer), "undelivered", "2")
			media := url.Values{"From": {""}, "MessagingServiceSid": {service}, "MediaUrl": {"https://media.example.test/synthetic"}}
			mms := checkServiceSegmentResponse(t, "media create", createSMSBodyForLimitTest(f, body, f.writer, media), "accepted", "0")
			setAge(mms.SID, 4*time.Hour)
			checkServiceSegmentResponse(t, "simulated media delivery", fetchSMSBodyForLimitTest(f, mms.SID, f.viewer), "delivered", "1")
			explicit := url.Values{"MessagingServiceSid": {service}}
			selected := checkServiceSegmentResponse(t, "explicit sender create", createSMSBodyForLimitTest(f, body, f.writer, explicit), "queued", "2")
			checkServiceSegmentResponse(t, "explicit sender fetch", fetchSMSBodyForLimitTest(f, selected.SID, f.viewer), "queued", "2")
			direct := checkServiceSegmentResponse(t, "direct sender create", createSMSBodyForLimitTest(f, body, f.writer, nil), "queued", "2")
			checkServiceSegmentResponse(t, "direct sender fetch", fetchSMSBodyForLimitTest(f, direct.SID, f.viewer), "queued", "2")
			list = f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil || len(page.Messages) != 6 {
				t.Fatal("completed scenarios were not listed")
			}
			want := map[string]string{id: "2", failed.SID: "0", dropped.SID: "2", mms.SID: "1", selected.SID: "2", direct.SID: "2"}
			for _, message := range page.Messages {
				if segments, ok := want[message.SID]; !ok || message.NumSegments != segments {
					t.Fatalf("listed unexpected segment count %q", message.NumSegments)
				}
			}
			config.TwilioCallbackDelay = 0
			instant := checkServiceSegmentResponse(t, "zero delay create", createSMSBodyForLimitTest(f, body, f.writer, senderless), "accepted", "0")
			after := checkServiceSegmentResponse(t, "zero delay fetch", fetchSMSBodyForLimitTest(f, instant.SID, f.viewer), "delivered", "2")
			if after.From != nil {
				t.Fatal("zero delay claimed a selected sender")
			}
		})
	}
}
