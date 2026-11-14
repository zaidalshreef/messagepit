package postmark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSearchCapturedEmail(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			if mode == "standalone" {
				config.SendGridAPIKey, f.writer, f.viewer = "synthetic-key", "synthetic-key", "synthetic-key"
			}
			var ids []string
			for i := range 3 {
				body := fmt.Sprintf(`{"From":"sender%d@example.test","To":"to%d@example.test","Cc":"copy%d@example.test","Bcc":"blind%d@example.test","Subject":"Subject %d","TextBody":"private-body-%d","Tag":"tag%d","Metadata":{"run":"test%d"},"Attachments":[{"Name":"file%d.txt","Content":"aGk=","ContentType":"text/plain"}]}`, i, i, i, i, i, i, i, i, i)
				w := f.request("/email", body, f.writer)
				var sent result
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil {
					t.Fatalf("send returned %d", w.Code)
				}
				ids = append(ids, sent.MessageID)
			}
			search := func(query, environment, secret string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/messages/outbound?"+query, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set(tokenHeader, secret)
				}
				w := httptest.NewRecorder()
				ListOutboundMessages(w, r)
				return w
			}
			check := func(query, id string, count int) {
				t.Helper()
				w := search(query, f.env, f.viewer)
				var response struct {
					TotalCount int
					Messages   []struct {
						MessageID, Subject, Tag, Status string
						Attachments                     []string
						Metadata                        map[string]string
						Bcc                             []struct{ Email string }
						Sandboxed                       bool
					}
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.TotalCount != count || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || strings.Contains(w.Body.String(), "private-body-") {
					t.Fatalf("search %q returned %d or incorrect count", query, w.Code)
				}
				if id != "" && (len(response.Messages) != 1 || response.Messages[0].MessageID != id || response.Messages[0].Status != "Processed" || !response.Messages[0].Sandboxed || len(response.Messages[0].Attachments) != 1 || len(response.Messages[0].Bcc) != 1) {
					t.Fatalf("search %q returned incorrect message", query)
				}
			}
			check("count=1&offset=0", "", 3)
			check("count=1&offset=100", "", 3)
			seen := map[string]bool{}
			for offset := range 3 {
				w := search(fmt.Sprintf("count=1&offset=%d", offset), f.env, f.viewer)
				var page struct {
					Messages []struct{ MessageID string }
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || seen[page.Messages[0].MessageID] {
					t.Fatal("pagination returned an incorrect or repeated message")
				}
				seen[page.Messages[0].MessageID] = true
			}
			if len(seen) != len(ids) {
				t.Fatal("pagination missed captures")
			}
			for _, query := range []string{"recipient=blind1%40example.test", "recipient=copy1%40example.test", "fromEmail=sender1%40example.test", "subject=Subject+1", "tag=tag1", "metadata_run=test1", "status=sent&messageStream=outbound"} {
				if strings.HasPrefix(query, "status=") {
					check(query, "", 3)
				} else {
					check(query, ids[1], 1)
				}
			}
			check("status=queued", "", 0)
			check("messageStream=unknown", "", 0)
			check("subject=%25", "", 0)
			check("metadata_run=test1%27+OR+1%3D1--", "", 0)
			check("fromDate="+url.QueryEscape("2099-01-01T00:00:00Z"), "", 0)
			check("toDate="+url.QueryEscape("2000-01-01T00:00:00Z"), "", 0)
			for _, query := range []string{"count=501", "count=0", "offset=-1", "count=2&offset=9999", "count=2&Count=2", "status=other", "fromdate=bad", "unknown=1", "metadata_run=a&metadata_other=b"} {
				if w := search(query, f.env, f.viewer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid query %q returned %d", query, w.Code)
				}
			}
			if mode != "standalone" {
				secret := ""
				if mode == "local" {
					_, secret, _ = storage.IssueServiceToken(context.Background(), f.other, "other viewer", access.Viewer, time.Hour)
				}
				w := search("", f.other, secret)
				if w.Code != http.StatusOK || strings.Contains(w.Body.String(), ids[0]) {
					t.Fatal("another environment received the capture")
				}
			}
			if mode != "open" {
				if w := search("", f.env, "wrong"); w.Code != http.StatusUnauthorized {
					t.Fatalf("invalid credential returned %d", w.Code)
				}
			}
		})
	}
}

func TestOutboundSearchDateZones(t *testing.T) {
	for _, tc := range []struct{ input, utc string }{
		{"2026-01-01T12:00:00", "2026-01-01T17:00:00Z"},
		{"2026-07-01T12:00:00", "2026-07-01T16:00:00Z"},
		{"2026-07-01T12:00:00Z", "2026-07-01T12:00:00Z"},
	} {
		date, err := outboundDate(tc.input)
		if err != nil || date.UTC().Format(time.RFC3339) != tc.utc {
			t.Fatalf("date %s was not interpreted correctly", tc.input)
		}
	}
}

func TestSearchCapturedEmailFailureAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "standalone")
	w := f.request("/email", validValidationMessage, "")
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil {
		t.Fatal("fixture capture failed")
	}
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/messages/outbound", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		ListOutboundMessages(w, r)
		return w
	}
	var id, metadata string
	var size int64
	if err := f.db.QueryRow(`SELECT ID, Metadata, Size FROM mailbox WHERE MessageID = ?`, sent.MessageID+"@devlab.invalid").Scan(&id, &metadata, &size); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = 'private-corruption-marker' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-corruption-marker") {
		t.Fatal("corrupt metadata did not fail safely")
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = ?, Size = ? WHERE ID = ?`, metadata, 33<<20, id); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized page returned %d", w.Code)
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Size = ? WHERE ID = ?`, size, id); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != http.StatusOK {
		t.Fatal("search did not recover after repair")
	}
}
