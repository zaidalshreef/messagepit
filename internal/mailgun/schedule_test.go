package mailgun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScheduledTimeValidation(t *testing.T) {
	now := time.Date(2026, time.November, 14, 9, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, value string
		want        time.Time
		invalid     bool
	}{
		{"future", now.Add(time.Hour).Format(time.RFC1123Z), now.Add(time.Hour), false},
		{"past", now.Add(-time.Second).Format(time.RFC1123Z), time.Time{}, false},
		{"now", now.Format(time.RFC1123Z), time.Time{}, false},
		{"maximum", now.Add(7 * 24 * time.Hour).Format(time.RFC1123Z), now.Add(7 * 24 * time.Hour), false},
		{"too late", now.Add(7*24*time.Hour + time.Second).Format(time.RFC1123Z), time.Time{}, true},
		{"UTC", now.Add(time.Hour).Format(time.RFC1123), now.Add(time.Hour), false},
		{"missing zone", "14 Nov 2026 10:30:00", time.Time{}, true},
		{"ambiguous zone", "14 Nov 2026 10:30:00 EST", time.Time{}, true},
		{"invalid offset hour", "14 Nov 2026 10:30:00 +2400", time.Time{}, true},
		{"invalid offset minute", "14 Nov 2026 10:30:00 +1260", time.Time{}, true},
		{"header injection", "14 Nov 2026 10:30:00 +0000\r\nX-Injected: yes", time.Time{}, true},
		{"empty", "", time.Time{}, true},
		{"oversized", strings.Repeat("x", 129), time.Time{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mailadapter.ParseScheduledTime(tc.value, now)
			if (err != nil) != tc.invalid || (!tc.invalid && !got.Equal(tc.want)) {
				t.Fatalf("scheduledTime(%q) = %v, %v; want %v invalid=%v", tc.value, got, err, tc.want, tc.invalid)
			}
		})
	}
}

func TestScheduledRequestsValidateBeforeCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"multipart", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				fields := []testField{
					textField("from", "sender@example.test"), textField("to", "one@example.test"),
					textField("subject", "Scheduled"), textField("text", "Synthetic"),
				}
				request := func(input []testField) *httptest.ResponseRecorder { return h.request(input, h.env, h.writer) }
				if format == "mime" {
					fields = []testField{textField("to", "one@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Scheduled\r\n\r\nSynthetic")}}
					request = func(input []testField) *httptest.ResponseRecorder {
						return requestPersonalizedMIME(t, h, input, h.env, h.writer)
					}
				}
				future := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
				for _, extra := range [][]testField{
					{textField("o:deliverytime", "tomorrow")},
					{textField("o:deliverytime", time.Now().Add(8*24*time.Hour).Format(time.RFC1123Z))},
					{textField("o:deliverytime", future.Format(time.RFC1123Z)), textField("o:deliverytime", future.Format(time.RFC1123Z))},
					{{name: "o:deliverytime", filename: "date.txt", data: []byte(future.Format(time.RFC1123Z))}},
				} {
					if w := request(append(append([]testField{}, fields...), extra...)); w.Code != http.StatusBadRequest {
						t.Fatalf("invalid schedule returned %d", w.Code)
					}
				}
				if queued, err := storage.ListScheduledEmails(context.Background(), h.env); err != nil || len(queued) != 0 {
					t.Fatal("invalid requests changed the scheduled queue")
				}
				if w := request(append(append([]testField{}, fields...), textField("o:deliverytime", time.Now().Add(-time.Minute).Format(time.RFC1123Z)))); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") != "" {
					t.Fatalf("past schedule was not captured immediately: %d", w.Code)
				}
				var captured int
				if mode == "standalone" {
					items, err := storage.List(0, 0, 10)
					if err != nil {
						t.Fatal(err)
					}
					captured = len(items)
				} else {
					captured = len(h.captures())
				}
				if captured != 1 {
					t.Fatalf("expected one immediate capture, got %d", captured)
				}
				w := request(append(append([]testField{}, fields...), textField("o:deliverytime", future.Format(time.RFC1123Z))))
				items, err := storage.ListScheduledEmails(context.Background(), h.env)
				if w.Code != http.StatusOK || err != nil || len(items) != 1 || items[0].ID != w.Header().Get("X-MIM-DevLab-Scheduled-ID") || !items[0].Due.Equal(future) {
					t.Fatalf("future schedule not queued: status=%d error=%v", w.Code, err)
				}
			})
		}
	}
}

func TestScheduledMultipartCapture(t *testing.T) {
	h := newTemplateHarness(t, "open")
	due := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", "first@example.test, second@example.test"),
		textField("subject", "Scheduled %recipient.name%"), textField("text", "Hello %recipient.name%"),
		textField("recipient-variables", `{"first@example.test":{"name":"First"},"second@example.test":{"name":"Second"}}`),
		textField("o:deliverytime", due.Format(time.RFC1123Z)),
	}
	w := h.request(fields, h.env, "")
	if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" {
		t.Fatalf("scheduled request returned %d: %s", w.Code, w.Body.String())
	}
	if len(h.captures()) != 0 {
		t.Fatal("scheduled email was captured immediately")
	}
	items, err := storage.ListScheduledEmails(context.Background(), h.env)
	if err != nil || len(items) != 1 || items[0].ID != w.Header().Get("X-MIM-DevLab-Scheduled-ID") || items[0].Count != 2 || !items[0].Due.Equal(due) {
		t.Fatalf("scheduled batch was not queued correctly: %v", err)
	}
}
