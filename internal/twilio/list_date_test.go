package twilio

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestListCapturedSMSFiltersSimulatedSentDate(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	config.TwilioCallbackDelay = time.Hour
	const account = "ACsynthetic"
	base := "/2010-04-01/Accounts/" + account + "/Messages.json"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			capture := func(env, owner, to, created, direction, from, service string) string {
				t.Helper()
				id := f.capture(t, env, owner, from, to, "synthetic date filter")
				when, err := time.Parse(time.RFC3339, created)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ?, Direction = ?, MessagingServiceSID = ? WHERE ID = ?`, when.UnixMilli(), direction, service, id); err != nil {
					t.Fatal(err)
				}
				return id
			}
			before := capture(f.env, account, "recipient", "2024-01-08T11:00:00Z", "outbound", "sender", "")
			first := capture(f.env, account, "recipient", "2024-01-09T23:30:00Z", "outbound", "sender", "")
			second := capture(f.env, account, "recipient", "2024-01-10T11:00:00Z", "outbound", "sender", "")
			service := capture(f.env, account, "recipient", "2024-01-09T22:30:00Z", "outbound", "", "MGsynthetic")
			after := capture(f.env, account, "recipient", "2024-01-11T11:00:00Z", "outbound", "sender", "")
			capture(f.env, account, "+15005550010", "2024-01-10T11:00:00Z", "outbound", "sender", "")
			capture(f.env, account, "recipient", "2024-01-10T11:00:00Z", "inbound", "sender", "")
			capture(f.env, account, "recipient", time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), "outbound", "sender", "")
			capture(f.env, "ACother", "recipient", "2024-01-10T11:00:00Z", "outbound", "sender", "")
			if mode != "standalone" {
				capture(f.other, account, "recipient", "2024-01-10T11:00:00Z", "outbound", "sender", "")
			}
			for _, tc := range []struct {
				name  string
				query url.Values
				want  []string
			}{
				{"exact", url.Values{"DateSent": {"2024-01-10"}, "PageSize": {"1"}}, []string{first, second, service}},
				{"SDK timestamp across UTC midnight", url.Values{"DateSent": {"2024-01-11T01:30:00+03:00"}}, []string{first, second, service}},
				{"on or after", url.Values{"DateSent": {">=2024-01-10"}}, []string{first, second, service, after}},
				{"on or before", url.Values{"DateSent<": {"2024-01-10"}}, []string{before, first, second, service}},
				{"on or before prefix", url.Values{"DateSent": {"<=2024-01-10"}}, []string{before, first, second, service}},
				{"range", url.Values{"DateSent>": {"2024-01-10"}, "DateSent<": {"2024-01-10"}}, []string{first, second, service}},
				{"queued is excluded", url.Values{"DateSent": {time.Now().UTC().Format(time.DateOnly)}}, nil},
			} {
				t.Run(tc.name, func(t *testing.T) {
					want, seen := map[string]bool{}, map[string]bool{}
					for _, id := range tc.want {
						want[id] = true
					}
					path := base + "?" + tc.query.Encode()
					for pages := 0; path != ""; pages++ {
						if pages > 10 {
							t.Fatal("date-filtered pagination did not terminate")
						}
						w := f.request(account, path, f.viewer, f.env)
						var response struct {
							Messages []twilioMessageResponse `json:"messages"`
							Next     *string                 `json:"next_page_uri"`
						}
						if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
							t.Fatalf("date-filtered list returned %d", w.Code)
						}
						for _, message := range response.Messages {
							if !want[message.SID] || seen[message.SID] || message.DateSent == nil {
								t.Fatal("date-filtered list returned an unexpected or duplicate capture")
							}
							seen[message.SID] = true
						}
						path = ""
						if response.Next != nil {
							path = *response.Next
						}
					}
					if len(seen) != len(want) {
						t.Fatalf("got %d date-filtered captures, want %d", len(seen), len(want))
					}
				})
			}
			w := f.request(account, base+"?DateSent=2024-01-10&PageSize=1", f.viewer, f.env)
			var page struct {
				Next *string `json:"next_page_uri"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Next == nil {
				t.Fatal("date-filtered list had no continuation")
			}
			next, err := url.Parse(*page.Next)
			if err != nil {
				t.Fatal(err)
			}
			query := next.Query()
			query.Set("DateSent", "2024-01-11")
			if response := f.request(account, base+"?"+query.Encode(), f.viewer, f.env); response.Code != http.StatusBadRequest {
				t.Fatal("date-filtered continuation accepted a different date")
			}
			for _, query := range []string{"DateSent=2024-02-30", "DateSent=", "DateSent=2024-01-10&DateSent=2024-01-11", "DateSent%3C=bad"} {
				if response := f.request(account, base+"?"+query, f.viewer, f.env); response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), "synthetic date filter") {
					t.Fatalf("invalid date query %q returned %d", query, response.Code)
				}
			}
		})
	}
}

func TestListCapturedSMSDateFilterContinuesAfterEmptyPage(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	config.TwilioCallbackDelay = 0
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	id := f.capture(t, f.env, account, "sender", "recipient", "older match")
	if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, time.Date(2024, 1, 10, 12, 0, 0, 0, time.UTC).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		f.capture(t, f.env, account, "sender", "recipient", "newer nonmatch")
	}
	path := "/2010-04-01/Accounts/" + account + "/Messages.json?DateSent=2024-01-10&PageSize=1"
	for page := 0; page < 3; page++ {
		w := f.request(account, path, f.viewer, f.env)
		var response struct {
			Messages []twilioMessageResponse `json:"messages"`
			Next     *string                 `json:"next_page_uri"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
			t.Fatalf("filtered page %d returned %d", page, w.Code)
		}
		if len(response.Messages) == 1 && response.Messages[0].SID == id {
			return
		}
		if len(response.Messages) != 0 || response.Next == nil {
			t.Fatal("empty filtered page could not continue")
		}
		path = *response.Next
	}
	t.Fatal("older matching capture was not returned")
}
