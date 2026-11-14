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

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestOutboundSearchInclusiveSubmillisecondBounds(t *testing.T) {
	f := newValidationFixture(t, "local")
	_, other, err := storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	created := func(subject, secret, timestamp string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"From": "sender@example.test", "To": "to@example.test", "Subject": subject, "TextBody": "Synthetic"})
		w := f.request("/email", string(body), secret)
		var sent result
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil {
			t.Fatalf("capture %s failed: %d", subject, w.Code)
		}
		instant, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = json_set(Metadata, '$.CapturedAt', ?) WHERE MessageID = ?`, instant.UnixMilli(), sent.MessageID+"@devlab.invalid"); err != nil {
			t.Fatal(err)
		}
		return sent.MessageID
	}
	first := created("first", f.writer, "2026-01-02T03:04:05.100Z")
	second := created("second", f.writer, "2026-01-02T03:04:05.101Z")
	third := created("other", other, "2026-01-02T03:04:05.101Z")
	search := func(secret, from, to string, offset string) *httptest.ResponseRecorder {
		t.Helper()
		query := url.Values{"count": {"1"}, "offset": {offset}}
		if from != "" {
			query.Set("fromdate", from)
		}
		if to != "" {
			query.Set("todate", to)
		}
		r := httptest.NewRequest(http.MethodGet, "/messages/outbound?"+query.Encode(), nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set(tokenHeader, secret)
		w := httptest.NewRecorder()
		ListOutboundMessages(w, r)
		return w
	}
	for _, tc := range []struct {
		name, from, to, offset string
		total                  int
		id                     string
	}{
		{"exact lower", "2026-01-02T03:04:05.100Z", "", "0", 2, second},
		{"page order", "2026-01-02T03:04:05.100Z", "", "1", 2, first},
		{"after lower", "2026-01-02T03:04:05.100000001Z", "", "0", 1, second},
		{"exact second", "2026-01-02T03:04:05.101Z", "", "0", 1, second},
		{"after second", "2026-01-02T03:04:05.101000001Z", "", "0", 0, ""},
		{"exact upper", "", "2026-01-02T03:04:05.100Z", "0", 1, first},
		{"fractional upper", "", "2026-01-02T03:04:05.100999999Z", "0", 1, first},
		{"between ticks", "2026-01-02T03:04:05.100000001Z", "2026-01-02T03:04:05.100999999Z", "0", 0, ""},
		{"exact single tick", "2026-01-02T03:04:05.100Z", "2026-01-02T03:04:05.100Z", "0", 1, first},
		{"explicit offset", "2026-01-01T22:04:05.100000001-05:00", "", "0", 1, second},
		{"eastern offset", "2026-01-01T22:04:05.100000001", "", "0", 1, second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := search(f.viewer, tc.from, tc.to, tc.offset)
			var result struct {
				TotalCount int
				Messages   []struct{ MessageID string }
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.TotalCount != tc.total || tc.id == "" && len(result.Messages) != 0 || tc.id != "" && (len(result.Messages) != 1 || result.Messages[0].MessageID != tc.id) {
				t.Fatalf("unexpected range result for %q to %q: HTTP %d %s", tc.from, tc.to, w.Code, w.Body.String())
			}
		})
	}
	if w := search(other, "2026-01-02T03:04:05.100000001Z", "", "0"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), third) || strings.Contains(w.Body.String(), second) {
		t.Fatal("fractional search crossed environments")
	}
	if w := search("wrong", "2026-01-02T03:04:05.100000001Z", "", "0"); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid credential read the search: %d", w.Code)
	}
	if w := search(f.viewer, "2026-01-02T03:04:05.101Z", "2026-01-02T03:04:05.100Z", "0"); w.Code != http.StatusBadRequest {
		t.Fatalf("reversed range returned %d", w.Code)
	}
	for _, date := range []string{"2026-01-02T03:04:05.1000000001Z", "2026-01-02T03:04:05.1000000000Z", "2026-01-02T03:04:05,1000000001Z"} {
		if w := search(f.viewer, date, "", "0"); w.Code != http.StatusBadRequest {
			t.Fatalf("excess lower-bound precision %q returned %d", date, w.Code)
		}
		if w := search(f.viewer, "", date, "0"); w.Code != http.StatusBadRequest {
			t.Fatalf("excess upper-bound precision %q returned %d", date, w.Code)
		}
	}
	if w := search(f.viewer, "2026-01-02T03:04:05.100000001Z", "", "0"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), second) {
		t.Fatal("search did not recover after rejected input")
	}
	for _, record := range []struct{ id, instant string }{{first, "1969-12-31T23:59:59.999Z"}, {second, "1970-01-01T00:00:00Z"}} {
		instant, err := time.Parse(time.RFC3339Nano, record.instant)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = json_set(Metadata, '$.CapturedAt', ?) WHERE MessageID = ?`, instant.UnixMilli(), record.id+"@devlab.invalid"); err != nil {
			t.Fatal(err)
		}
	}
	w := search(f.viewer, "1969-12-31T23:59:59.999000001Z", "1970-01-01T00:00:00Z", "0")
	var preEpoch struct {
		TotalCount int
		Messages   []struct{ MessageID string }
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &preEpoch) != nil || preEpoch.TotalCount != 1 || len(preEpoch.Messages) != 1 || preEpoch.Messages[0].MessageID != second {
		t.Fatalf("pre-epoch fractional bound returned %d: %s", w.Code, w.Body.String())
	}
}
