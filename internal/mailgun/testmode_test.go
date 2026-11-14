package mailgun

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestTestModeUsesLocalCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			request := func(format string, options []testField, secret string, validate bool) *httptest.ResponseRecorder {
				t.Helper()
				fields := []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Synthetic"), textField("text", "Synthetic")}
				if format == "mime" {
					fields = []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic")}}
				}
				body, contentType := testMultipart(t, append(fields, options...))
				r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", contentType)
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", h.env)
				}
				if secret != "" {
					r.SetBasicAuth("api", secret)
				}
				if validate {
					r.Header.Set("X-DevLab-Validate-Only", "true")
				}
				w := httptest.NewRecorder()
				if format == "mime" {
					CreateMIMEMessage(w, r)
				} else {
					CreateMessage(w, r)
				}
				return w
			}
			for _, format := range []string{"multipart", "mime"} {
				for _, value := range []string{"yes", "true", "no"} {
					w := request(format, []testField{textField("o:testmode", value)}, h.writer, false)
					if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
						t.Errorf("%s %q returned %d without local simulation", format, value, w.Code)
					}
				}
				for _, options := range [][]testField{
					{textField("o:testmode", "")},
					{textField("o:testmode", "invalid")},
					{textField("o:testmode", "yes"), textField("o:testmode", "no")},
					{{name: "o:testmode", filename: "option.txt", data: []byte("yes")}},
				} {
					if w := request(format, options, h.writer, false); w.Code != http.StatusBadRequest {
						t.Errorf("invalid %s option returned %d", format, w.Code)
					}
				}
				if mode == "local" && request(format, []testField{textField("o:testmode", "yes")}, h.viewer, false).Code != http.StatusUnauthorized {
					t.Error("viewer could capture a test-mode message")
				}
				w := request(format, []testField{textField("o:testmode", "yes")}, h.writer, true)
				if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
					t.Errorf("%s validation-only request returned %d", format, w.Code)
				}
			}
			expected := uint64(6)
			if mode == "local" {
				h.add(storage.EmailTemplate{Name: "Test mode", Reference: "testmode", Subject: "Hello {{name}}", Text: "Synthetic"})
				if w := h.request(append(templateFields("testmode"), textField("o:testmode", "yes")), h.env, h.writer); w.Code != http.StatusOK {
					t.Fatalf("template capture returned %d", w.Code)
				}
				expected++
				scheduled := []testField{textField("o:testmode", "yes"), textField("o:deliverytime", time.Now().Add(time.Hour).Format(time.RFC1123Z))}
				w := request("mime", scheduled, h.writer, false)
				items, err := storage.ListScheduledEmails(context.Background(), h.env)
				if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" || err != nil || len(items) != 1 {
					t.Fatal("test-mode message did not use the existing schedule queue")
				}
			}
			if storage.CountTotal() != expected {
				t.Fatalf("expected %d local captures, got %d", expected, storage.CountTotal())
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("captures reached another environment")
				}
			}
		})
	}
}
