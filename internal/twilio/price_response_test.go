package twilio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func assertUnknownSMSPrice(t *testing.T, context string, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code != http.StatusOK && response.Code != http.StatusCreated {
		t.Fatalf("%s returned %d", context, response.Code)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &object); err != nil {
		t.Fatalf("%s returned invalid JSON: %v", context, err)
	}
	for _, field := range []string{"price", "price_unit"} {
		value, exists := object[field]
		if !exists || string(value) != "null" {
			t.Errorf("%s has %s=%s, expected an explicit null", context, field, value)
		}
	}
}

func TestSMSUnknownPriceAcrossResponsePaths(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			config.TwilioCallbackDelay = 0
			type sent struct {
				SID string `json:"sid"`
			}
			for _, caseInfo := range []struct {
				name  string
				extra url.Values
			}{
				{"ordinary", nil},
				{"failure", url.Values{"To": {"+15005550010"}}},
				{"media", url.Values{"MediaUrl": {"https://media.example.test/synthetic"}}},
				{"service", url.Values{"From": {""}, "MessagingServiceSid": {"MG00000000000000000000000000000001"}}},
			} {
				create := createSMSBodyForLimitTest(f, "synthetic-content", f.writer, caseInfo.extra)
				assertUnknownSMSPrice(t, caseInfo.name+" create", create)
				var created sent
				if json.Unmarshal(create.Body.Bytes(), &created) != nil || created.SID == "" {
					t.Fatal("create did not return a message ID")
				}
				fetch := fetchSMSBodyForLimitTest(f, created.SID, f.viewer)
				assertUnknownSMSPrice(t, caseInfo.name+" fetch", fetch)
				if mode == "local" {
					denied := fetchSMSBodyForLimitTest(f, created.SID, f.foreign)
					if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), "synthetic-content") {
						t.Fatal("another environment accessed the capture")
					}
				}
				if caseInfo.name == "ordinary" {
					update := updateSMSRequest("ACsynthetic", created.SID, f.writer, f.env, "Body=")
					assertUnknownSMSPrice(t, "updated message", update)
				}
			}
			// Older incoming captures use the same response without inventing pricing.
			id := f.capture(t, f.env, "ACsynthetic", "sender", "recipient", "synthetic-incoming")
			database := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer database.Close()
			if _, err := database.Exec(`UPDATE sms_mailbox SET Direction = 'inbound' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			assertUnknownSMSPrice(t, "incoming fetch", fetchSMSBodyForLimitTest(f, id, f.viewer))
			list := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
			if list.Code != http.StatusOK {
				t.Fatalf("list returned %d", list.Code)
			}
			var page struct {
				Messages []map[string]json.RawMessage `json:"messages"`
			}
			if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Messages) != 5 {
				t.Fatalf("list has wrong captures: %v", err)
			}
			for i, message := range page.Messages {
				for _, field := range []string{"price", "price_unit"} {
					if raw, ok := message[field]; !ok || string(raw) != "null" {
						t.Errorf("list %d has %s=%s, expected an explicit null", i, field, raw)
					}
				}
			}
			// Failed reads stay generic; repaired metadata returns the same unpriced shape.
			var original string
			if err := database.QueryRow(`SELECT MediaURLs FROM sms_mailbox WHERE ID = ?`, id).Scan(&original); err != nil {
				t.Fatal(err)
			}
			if _, err := database.Exec(`UPDATE sms_mailbox SET MediaURLs = 'private-corrupt-marker' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			broken := fetchSMSBodyForLimitTest(f, id, f.viewer)
			if broken.Code != http.StatusInternalServerError || strings.Contains(broken.Body.String(), "synthetic-incoming") || strings.Contains(broken.Body.String(), "private-corrupt-marker") {
				t.Fatal("corrupt capture leaked data or did not fail")
			}
			if _, err := database.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, original, id); err != nil {
				t.Fatal(err)
			}
			assertUnknownSMSPrice(t, fmt.Sprintf("%s recovered fetch", mode), fetchSMSBodyForLimitTest(f, id, f.viewer))
		})
	}
}
