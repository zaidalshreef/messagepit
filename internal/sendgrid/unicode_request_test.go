package sendgrid

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestJSONEmailRejectsInvalidUnicodeBeforeCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			request := func(body string, validation, compressed bool, secret string) *httptest.ResponseRecorder {
				t.Helper()
				var data bytes.Buffer
				if compressed {
					writer := gzip.NewWriter(&data)
					if _, err := writer.Write([]byte(body)); err != nil {
						t.Fatal(err)
					}
					if err := writer.Close(); err != nil {
						t.Fatal(err)
					}
				} else {
					data.WriteString(body)
				}
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", &data)
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", f.environment)
				}
				if secret != "" {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				if validation {
					r.Header.Set(mailadapter.ValidationOnlyHeader, "true")
				}
				if compressed {
					r.Header.Set("Content-Encoding", "gzip")
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			payload := func(scheduled bool) string {
				fields := map[string]any{
					"subject": "SUBJECT_MARKER",
					"content": []map[string]string{{"type": "text/plain", "value": "BODY_MARKER"}},
					"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "first@example.test"}}},
						{"to": []map[string]string{{"email": "second@example.test", "name": "NAME_MARKER"}}},
					},
					"attachments":   []map[string]string{{"content": "c3ludGhldGlj", "filename": "FILE_MARKER.txt"}},
					"custom_args":   map[string]string{"META_MARKER": "metadata"},
					"future_option": map[string]string{"value": "UNKNOWN_MARKER"},
				}
				if scheduled {
					fields["send_at"] = time.Now().Add(time.Hour).Unix()
				}
				return validPayload(t, fields)
			}
			cases := []struct{ name, marker, invalid string }{
				{"unpaired high subject", "SUBJECT_MARKER", `\ud800`},
				{"unpaired low body", "BODY_MARKER", `\udfff`},
				{"invalid UTF-8 body", "BODY_MARKER", "bad\xffbytes"},
				{"invalid UTF-8 sequence", "BODY_MARKER", "bad\xed\xa0\x80bytes"},
				{"mismatched pair later personalization", "NAME_MARKER", `\ud83d\u0061`},
				{"unpaired attachment filename", "FILE_MARKER", `\ud800`},
				{"unpaired metadata key", "META_MARKER", `\ud800`},
				{"unpaired unknown value", "UNKNOWN_MARKER", `\ud800`},
			}
			for _, variant := range []string{"immediate", "scheduled", "validation"} {
				for _, tc := range cases {
					body := strings.Replace(payload(variant == "scheduled"), tc.marker, tc.invalid, 1)
					w := request(body, variant == "validation", false, f.secret)
					if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid JSON") {
						t.Errorf("%s %s returned %d: %s", variant, tc.name, w.Code, w.Body.String())
					}
				}
			}
			compressed := strings.Replace(payload(false), "BODY_MARKER", `\ud800`, 1)
			if w := request(compressed, false, true, f.secret); w.Code != http.StatusBadRequest {
				t.Errorf("compressed invalid Unicode returned %d", w.Code)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
				t.Error("invalid Unicode created captures or scheduled work")
			}
			if f.other != "" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Error("invalid requests crossed environments")
				}
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "unicode viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if w := request(compressed, false, false, viewer); w.Code != http.StatusUnauthorized {
					t.Errorf("viewer request returned %d", w.Code)
				}
			}
			validPayload := func(scheduled bool) string {
				body := strings.ReplaceAll(payload(scheduled), "SUBJECT_MARKER", `اختبار \ud83d\ude80`)
				body = strings.ReplaceAll(body, "BODY_MARKER", `مرحبا \ud83d\ude80 literal \\ud800 \ufffd`)
				return strings.ReplaceAll(body, "FILE_MARKER", `résumé-\ud83d\ude80`)
			}
			valid := validPayload(false)
			if w := request(valid, true, true, f.secret); w.Code != http.StatusOK || len(f.messages(t)) != 0 {
				t.Fatalf("valid compressed validation returned %d", w.Code)
			}
			if w := request(valid, false, false, f.secret); w.Code != http.StatusAccepted {
				t.Fatalf("valid retry returned %d: %s", w.Code, w.Body.String())
			}
			messages := f.messages(t)
			if len(messages) != 2 {
				t.Fatalf("valid retry produced %d messages", len(messages))
			}
			for _, summary := range messages {
				message, err := storage.ReadMessage(summary.ID)
				if err != nil || message.Subject != "اختبار 🚀" || !strings.Contains(message.Text, `مرحبا 🚀 literal \ud800 �`) || len(message.Attachments) != 1 || message.Attachments[0].FileName != "résumé-🚀.txt" {
					t.Fatalf("valid Unicode content changed: %s, %v", fmt.Sprint(message), err)
				}
			}
			if w := request(validPayload(true), false, false, f.secret); w.Code != http.StatusAccepted {
				t.Fatalf("valid scheduled retry returned %d", w.Code)
			}
			queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || len(f.messages(t)) != 2 {
				t.Fatal("valid scheduled retry did not create exactly one queued batch")
			}
		})
	}
}
