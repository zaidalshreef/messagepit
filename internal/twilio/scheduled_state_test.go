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

func TestScheduledSMSStateProjection(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	config.TwilioCallbackDelay = time.Second
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	created := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	due := created.Add(time.Hour)
	message := storage.SMSMessage{ID: "SMsynthetic", AccountSID: "ACsynthetic", To: "+15552223333", Body: "synthetic", Direction: "outbound", MessagingServiceSID: "MGsynthetic", Created: created, ScheduledAt: due.UnixMilli()}
	for _, test := range []struct {
		now      time.Time
		status   string
		updated  time.Time
		dateSent bool
		segments string
	}{
		{due.Add(-time.Millisecond), "scheduled", created, false, "0"},
		{due, "queued", due, false, "0"},
		{due.Add(time.Second), "sent", due.Add(time.Second), true, "1"},
		{due.Add(2 * time.Second), "delivered", due.Add(2 * time.Second), true, "1"},
	} {
		step, updated := simulatedState(message, test.now)
		response := capturedMessageResponse(message, message.AccountSID, test.now)
		if step.Status != test.status || !updated.Equal(test.updated) || response.Status != test.status || (response.DateSent != nil) != test.dateSent || response.NumSegments != test.segments {
			t.Errorf("at %s got status %s, date sent present %t and %s segments", test.now, step.Status, response.DateSent != nil, response.NumSegments)
		}
		if test.dateSent && response.DateSent != nil && *response.DateSent != due.Add(time.Second).Format(time.RFC1123Z) {
			t.Fatal("simulated send time did not start at the scheduled time")
		}
	}
	filter, err := parseSMSListDates(url.Values{"DateSent": {"2030-01-01"}})
	if err != nil || filter.matches(message, due.Add(-time.Millisecond)) || !filter.matches(message, due.Add(time.Second)) {
		t.Fatal("date filter did not use the simulated scheduled send")
	}
	message.CanceledAt = created.Add(time.Minute).UnixMilli()
	for _, now := range []time.Time{created.Add(2 * time.Minute), due.Add(time.Hour)} {
		step, updated := simulatedState(message, now)
		response := capturedMessageResponse(message, message.AccountSID, now)
		if step.Status != "canceled" || updated.UnixMilli() != message.CanceledAt || response.DateSent != nil || response.NumSegments != "0" || filter.matches(message, now) {
			t.Fatal("canceled message advanced or reported a simulated send")
		}
	}
}

func TestScheduledSMSFetchAndListProjection(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			id := f.capture(t, f.env, "ACsynthetic", "sender", "recipient", "synthetic scheduled body")
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			due := time.Now().Add(time.Hour).UnixMilli()
			if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ? WHERE ID = ?`, due, id); err != nil {
				t.Fatal(err)
			}
			for _, status := range []string{"scheduled", "canceled"} {
				if status == "canceled" {
					if _, err := db.Exec(`UPDATE sms_mailbox SET CanceledAt = ? WHERE ID = ?`, due-1000, id); err != nil {
						t.Fatal(err)
					}
				}
				fetched := fetchSMSBodyForLimitTest(f, id, f.viewer)
				var message twilioMessageResponse
				if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &message) != nil || message.Status != status || message.DateSent != nil {
					t.Fatalf("fetch did not report %s: HTTP %d", status, fetched.Code)
				}
				listed := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env)
				var page struct {
					Messages []twilioMessageResponse `json:"messages"`
				}
				if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].Status != status {
					t.Fatalf("list did not report %s: HTTP %d", status, listed.Code)
				}
			}
			if mode == "local" && fetchSMSBodyForLimitTest(f, id, f.foreign).Code != http.StatusNotFound {
				t.Fatal("scheduled message escaped its environment")
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = 'private-invalid-marker', CanceledAt = 0 WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			for _, response := range []*httptest.ResponseRecorder{
				fetchSMSBodyForLimitTest(f, id, f.viewer),
				f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=10", f.viewer, f.env),
			} {
				if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "private-invalid-marker") || strings.Contains(response.Body.String(), "synthetic scheduled body") {
					t.Fatalf("corrupt schedule did not fail closed: HTTP %d", response.Code)
				}
			}
		})
	}
}
