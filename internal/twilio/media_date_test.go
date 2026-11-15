package twilio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMediaDateFilteringScopePagingAndRecovery(t *testing.T) {
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "standalone-anonymous", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixtureMode := mode
			if mode == "standalone-anonymous" {
				fixtureMode = "standalone"
			}
			f := newSMSListFixture(t, fixtureMode)
			if mode == "standalone-anonymous" {
				config.TwilioAuthToken, f.writer, f.viewer = "", "", ""
			}
			id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{AccountSID: account, From: "sender", To: "recipient", Body: "synthetic", MediaURLs: []string{"https://example.test/one?private=synthetic-secret", "https://example.test/two"}})
			if err != nil {
				t.Fatal(err)
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			at := func(value string) {
				t.Helper()
				date, err := time.Parse(time.RFC3339, value)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, date.UnixMilli(), id); err != nil {
					t.Fatal(err)
				}
			}
			at("2024-01-10T12:00:00Z")
			call := func(t *testing.T, query string) *mediaDatePage {
				t.Helper()
				w := mediaRequest(f, account, id, "", query, f.viewer, f.env, "list")
				var page mediaDatePage
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("media date query %q returned %d", query, w.Code)
				}
				return &page
			}
			for _, tc := range []struct {
				name  string
				query url.Values
				count int
			}{
				{"exact", url.Values{"DateCreated": {"2024-01-10"}}, 2},
				{"different day", url.Values{"DateCreated": {"2024-01-09"}}, 0},
				{"UTC timestamp", url.Values{"DateCreated": {"2024-01-11T01:30:00+03:00"}}, 2},
				{"before midnight", url.Values{"DateCreated<": {"2024-01-10"}}, 0},
				{"before next midnight", url.Values{"DateCreated<": {"2024-01-11"}}, 2},
				{"at or after midnight", url.Values{"DateCreated>": {"2024-01-10"}}, 2},
				{"after next midnight", url.Values{"DateCreated>": {"2024-01-11"}}, 0},
				{"prefix before", url.Values{"DateCreated": {"<=2024-01-11"}}, 2},
				{"prefix after", url.Values{"DateCreated": {">=2024-01-10"}}, 2},
				{"range", url.Values{"DateCreated>": {"2024-01-10"}, "DateCreated<": {"2024-01-11"}}, 2},
				{"disjoint", url.Values{"DateCreated>": {"2024-01-12"}, "DateCreated<": {"2024-01-11"}}, 0},
			} {
				t.Run(tc.name, func(t *testing.T) {
					page := call(t, tc.query.Encode())
					if len(page.Items) != tc.count {
						t.Fatalf("got %d results, want %d", len(page.Items), tc.count)
					}
				})
			}
			at("2024-01-10T00:00:00Z")
			if page := call(t, url.Values{"DateCreated<": {"2024-01-10"}}.Encode()); len(page.Items) != 2 {
				t.Fatal("before filter omitted its midnight boundary")
			}
			at("2024-01-10T00:00:00.001Z")
			if page := call(t, url.Values{"DateCreated<": {"2024-01-10"}}.Encode()); len(page.Items) != 0 {
				t.Fatal("before filter included a value after midnight")
			}
			at("2024-01-10T12:00:00Z")
			filters := url.Values{"DateCreated": {"2024-01-10"}, "DateCreated>": {"2024-01-09"}, "DateCreated<": {"2024-01-11"}, "PageSize": {"1"}}
			page := call(t, filters.Encode())
			if len(page.Items) != 1 || page.Next == nil || page.Prev != nil {
				t.Fatal("matching filter did not produce a continuation")
			}
			firstID := page.Items[0].SID
			continuation, err := url.Parse(*page.Next)
			if err != nil || continuation.Host != "" || continuation.Scheme != "" || strings.Contains(*page.Next, "synthetic-secret") {
				t.Fatal("continuation did not preserve the filter safely")
			}
			for _, name := range []string{"DateCreated", "DateCreated>", "DateCreated<"} {
				first, err := url.Parse(page.First)
				if err != nil || first.Query().Get(name) != filters.Get(name) || continuation.Query().Get(name) != filters.Get(name) {
					t.Fatal("first or next page dropped a date filter")
				}
			}
			page = call(t, continuation.RawQuery)
			if len(page.Items) != 1 || page.Items[0].SID == firstID || page.Next != nil || page.Prev == nil {
				t.Fatal("second filtered page was incorrect")
			}
			back, err := url.Parse(*page.Prev)
			if err != nil || back.Query().Get("DateCreated") != "2024-01-10" || call(t, back.RawQuery).Items[0].SID != firstID {
				t.Fatal("previous page dropped the filter")
			}
			for _, query := range []string{"DateCreated=", "DateCreated=2024-02-30", "DateCreated=private-secret", "DateCreated=2024-01-10&DateCreated=2024-01-11", "DateCreated%3C=bad", "dateCreated=2024-01-10", "DateCreated%3C=%3E%3D2024-01-10"} {
				w := mediaRequest(f, account, id, "", query, f.viewer, f.env, "list")
				if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "private-secret") {
					t.Fatalf("invalid date query returned %d or exposed input", w.Code)
				}
			}
			if w := mediaRequest(f, "ACother", id, "", "DateCreated=2024-01-10", f.viewer, f.env, "list"); w.Code != http.StatusNotFound {
				t.Fatal("other account accessed filtered media")
			}
			if mode == "local" {
				if w := mediaRequest(f, account, id, "", "DateCreated=2024-01-10", f.foreign, f.env, "list"); w.Code != http.StatusNotFound {
					t.Fatal("other environment accessed filtered media")
				}
			} else if mode == "open" {
				if w := mediaRequest(f, account, id, "", "DateCreated=2024-01-10", "", f.other, "list"); w.Code != http.StatusNotFound {
					t.Fatal("other open environment accessed filtered media")
				}
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = 'synthetic-private-corrupt' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			if w := mediaRequest(f, account, id, "", "DateCreated=2024-01-09", f.viewer, f.env, "list"); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "synthetic-private-corrupt") {
				t.Fatal("unreadable filtered capture was exposed or accepted")
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = '["https://example.test/one?private=synthetic-secret","https://example.test/two"]' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			if page := call(t, "DateCreated=2024-01-10"); len(page.Items) != 2 {
				t.Fatal("valid filter did not recover after invalid requests and repair")
			}
		})
	}
}

type mediaDatePage struct {
	Items []simulatedMedia `json:"media_list"`
	Next  *string          `json:"next_page_uri"`
	Prev  *string          `json:"previous_page_uri"`
	First string           `json:"first_page_uri"`
}
