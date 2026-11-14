package postmark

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
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestOutboundReceiptTimeMatchesSearch(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			oldUseDates := config.UseMessageDates
			config.UseMessageDates = mode == "open"
			t.Cleanup(func() { config.UseMessageDates = oldUseDates })
			before := time.Now().UTC().Truncate(time.Millisecond)
			w := f.request("/email", `{"From":"sender@example.test","To":"to@example.test","TextBody":"Synthetic"}`, f.writer)
			after := time.Now().UTC().Truncate(time.Millisecond)
			var sent result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.MessageID == "" {
				t.Fatalf("capture failed: %d", w.Code)
			}
			// An inbox timestamp can reflect a message date or historical migration.
			if _, err := f.db.Exec(`UPDATE mailbox SET Created = ? WHERE MessageID = ?`, int64(946684800000), sent.MessageID+"@devlab.invalid"); err != nil {
				t.Fatal(err)
			}
			request := func(endpoint, env, secret string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodGet, endpoint, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if env != "" {
					r.Header.Set("X-DevLab-Environment", env)
				}
				if secret != "" {
					r.Header.Set(tokenHeader, secret)
				}
				response := httptest.NewRecorder()
				if endpoint == "/detail" {
					r = mux.SetURLVars(r, map[string]string{"messageid": sent.MessageID})
					GetOutboundMessageDetails(response, r)
				} else {
					ListOutboundMessages(response, r)
				}
				return response
			}
			detail := request("/detail", f.env, f.viewer)
			var got struct{ ReceivedAt *string }
			if detail.Code != http.StatusOK || json.Unmarshal(detail.Body.Bytes(), &got) != nil || got.ReceivedAt == nil {
				t.Fatalf("receipt time missing: HTTP %d", detail.Code)
			}
			instant, err := time.Parse(time.RFC3339Nano, *got.ReceivedAt)
			if err != nil || instant.Before(before) || instant.After(after) {
				t.Fatalf("receipt time does not represent local capture: %q", *got.ReceivedAt)
			}
			query := url.Values{"count": {"10"}, "offset": {"0"}, "fromdate": {*got.ReceivedAt}, "todate": {*got.ReceivedAt}}
			search := request("/messages/outbound?"+query.Encode(), f.env, f.viewer)
			var page struct {
				TotalCount int
				Messages   []struct {
					MessageID  string
					ReceivedAt *string
				}
			}
			if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &page) != nil || page.TotalCount != 1 || len(page.Messages) != 1 || page.Messages[0].MessageID != sent.MessageID || page.Messages[0].ReceivedAt == nil || *page.Messages[0].ReceivedAt != *got.ReceivedAt {
				t.Fatalf("detail and date search disagree: HTTP %d", search.Code)
			}
			if f.other != "" {
				secret := f.viewer
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(context.Background(), f.other, "other viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
				if hidden := request("/detail", f.other, secret); hidden.Code != http.StatusNotFound {
					t.Fatalf("another environment accessed a capture: %d", hidden.Code)
				}
			}
			// Historical captures do not establish a reliable local capture time.
			if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = json_remove(Metadata, '$.CapturedAt') WHERE MessageID = ?`, sent.MessageID+"@devlab.invalid"); err != nil {
				t.Fatal(err)
			}
			detail = request("/detail", f.env, f.viewer)
			got.ReceivedAt = nil
			if detail.Code != http.StatusOK || json.Unmarshal(detail.Body.Bytes(), &got) != nil || got.ReceivedAt != nil {
				t.Fatal("legacy receipt time was presented as known")
			}
			search = request("/messages/outbound?"+query.Encode(), f.env, f.viewer)
			if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &page) != nil || page.TotalCount != 0 {
				t.Fatal("a legacy capture with unknown time matched a date filter")
			}
			search = request("/messages/outbound?count=10&offset=0", f.env, f.viewer)
			if search.Code != http.StatusOK || json.Unmarshal(search.Body.Bytes(), &page) != nil || page.TotalCount != 1 || len(page.Messages) != 1 || page.Messages[0].ReceivedAt != nil {
				t.Fatal("legacy capture was not available without a date filter")
			}
		})
	}
}

func TestReceiptTimeSurvivesMessageDateAndRestart(t *testing.T) {
	f := newValidationFixture(t, "standalone")
	oldUseDates := config.UseMessageDates
	config.UseMessageDates = true
	t.Cleanup(func() { config.UseMessageDates = oldUseDates })
	before := time.Now().UTC().Truncate(time.Millisecond)
	messageID := "00000000-0000-4000-8000-000000000001"
	raw := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nDate: Sat, 01 Jan 2000 00:00:00 +0000\r\nMessage-ID: <" + messageID + "@devlab.invalid>\r\n\r\nSynthetic\r\n")
	username := "postmark"
	id, err := storage.Store(&raw, &username)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC().Truncate(time.Millisecond)
	message, err := storage.ReadMessage(id)
	if err != nil || message.Date.Year() != 2000 || message.CapturedAt == nil || message.CapturedAt.Before(before) || message.CapturedAt.After(after) {
		t.Fatalf("message date and local capture time were not kept separately: %v", err)
	}
	var storedCreated int64
	if err := f.db.QueryRow(`SELECT Created FROM mailbox WHERE ID = ?`, id).Scan(&storedCreated); err != nil || storedCreated != 946684800000 {
		t.Fatalf("message date setting did not preserve the inbox date: %v", err)
	}
	want := *message.CapturedAt
	storage.ReindexAll()
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	message, err = storage.ReadMessage(id)
	if err != nil || message.CapturedAt == nil || !message.CapturedAt.Equal(want) || message.Date.Year() != 2000 {
		t.Fatal("capture time changed after reindex or restart")
	}
	instant := want.Format(time.RFC3339Nano)
	query := url.Values{"count": {"10"}, "offset": {"0"}, "fromdate": {instant}, "todate": {instant}}
	r := httptest.NewRequest(http.MethodGet, "/messages/outbound?"+query.Encode(), nil)
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	ListOutboundMessages(w, r)
	var page struct {
		TotalCount int
		Messages   []struct {
			MessageID  string
			ReceivedAt *string
		}
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.TotalCount != 1 || len(page.Messages) != 1 || page.Messages[0].MessageID != messageID || page.Messages[0].ReceivedAt == nil || *page.Messages[0].ReceivedAt != instant {
		t.Fatal("search did not use the persisted capture time")
	}
}

func TestReceiptTimeRejectsCorruptMetadataAndRecovers(t *testing.T) {
	f := newValidationFixture(t, "local")
	w := f.request("/email", `{"From":"sender@example.test","To":"to@example.test","TextBody":"private-body-marker"}`, f.writer)
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil {
		t.Fatal("capture failed")
	}
	var original string
	if err := f.db.QueryRow(`SELECT Metadata FROM mailbox WHERE MessageID = ?`, sent.MessageID+"@devlab.invalid").Scan(&original); err != nil {
		t.Fatal(err)
	}
	detail := func() *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/detail", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set(tokenHeader, f.viewer)
		r = mux.SetURLVars(r, map[string]string{"messageid": sent.MessageID})
		w := httptest.NewRecorder()
		GetOutboundMessageDetails(w, r)
		return w
	}
	for _, invalid := range []any{"private-invalid-marker", int64(253402300800000)} {
		if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = json_set(?, '$.CapturedAt', ?) WHERE MessageID = ?`, original, invalid, sent.MessageID+"@devlab.invalid"); err != nil {
			t.Fatal(err)
		}
		w := detail()
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-") {
			t.Fatal("invalid capture timestamp was exposed or accepted")
		}
		search := httptest.NewRequest(http.MethodGet, "/messages/outbound?fromdate=2020-01-01&count=10", nil)
		search.RemoteAddr = "127.0.0.1:1234"
		search.Header.Set(tokenHeader, f.viewer)
		page := httptest.NewRecorder()
		ListOutboundMessages(page, search)
		if page.Code != http.StatusInternalServerError || strings.Contains(page.Body.String(), "private-") {
			t.Fatal("date search hid invalid capture timestamp metadata")
		}
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = ? WHERE MessageID = ?`, original, sent.MessageID+"@devlab.invalid"); err != nil {
		t.Fatal(err)
	}
	if w := detail(); w.Code != http.StatusOK {
		t.Fatal("capture did not recover after valid metadata was restored")
	}
	_, otherWriter, err := storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other := f.request("/email", `{"From":"sender@example.test","To":"other@example.test","TextBody":"other-private-marker"}`, otherWriter)
	var otherSent result
	if other.Code != http.StatusOK || json.Unmarshal(other.Body.Bytes(), &otherSent) != nil {
		t.Fatal("other environment capture failed")
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = json_set(Metadata, '$.CapturedAt', 'invalid') WHERE MessageID = ?`, otherSent.MessageID+"@devlab.invalid"); err != nil {
		t.Fatal(err)
	}
	search := httptest.NewRequest(http.MethodGet, "/messages/outbound?fromdate=2020-01-01&count=10", nil)
	search.RemoteAddr = "127.0.0.1:1234"
	search.Header.Set(tokenHeader, f.viewer)
	page := httptest.NewRecorder()
	ListOutboundMessages(page, search)
	if page.Code != http.StatusOK || strings.Contains(page.Body.String(), "other-private-marker") {
		t.Fatal("another environment's invalid timestamp affected this search")
	}
}
