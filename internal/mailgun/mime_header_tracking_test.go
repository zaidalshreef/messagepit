package mailgun

import (
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMIMEHeaderTrackingCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Track: yes\r\nX-Mailgun-Track-Opens: no\r\nX-Mailgun-Track-Clicks: htmlonly\r\n\r\nBody"
			fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}}
			if mode == "local" {
				if response := requestPersonalizedMIME(t, h, fields, h.env, h.viewer); response.Code != http.StatusUnauthorized {
					t.Fatalf("viewer got %d", response.Code)
				}
			}
			response := requestPersonalizedMIME(t, h, fields, h.env, h.writer)
			if response.Code != http.StatusOK {
				t.Fatalf("capture got %d: %s", response.Code, response.Body.String())
			}
			items := batchCaptures(t, h)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Tracking == nil || message.Tracking.Global != "enabled" || message.Tracking.Opens == nil || *message.Tracking.Opens || message.Tracking.Links != "html-only" || message.TrackingUnavailable {
				t.Fatalf("tracking wrong: %+v %v", message, err)
			}
			stored, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(stored), "X-Mailgun-Track-Clicks: htmlonly") || !strings.Contains(string(stored), "Body") {
				t.Fatal("original MIME was changed")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("tracking crossed environments")
				}
			}
		})
	}
}

func TestMIMEHeaderTrackingFormPrecedenceAndInvalid(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Track-Opens: yes\r\nX-Mailgun-Track-Opens: no\r\n\r\nBody"
	fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}}
	if response := requestPersonalizedMIME(t, h, fields, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("invalid header rejected capture: %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 1 {
		t.Fatalf("got %d captures", len(items))
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || !message.TrackingUnavailable || message.Tracking != nil {
		t.Fatal("ambiguous request was not marked unavailable")
	}
	fields = append(fields, textField("o:tracking-opens", "no"))
	if response := requestPersonalizedMIME(t, h, fields, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("form request failed: %d", response.Code)
	}
	items = batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err = storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if message.Tracking != nil && message.Tracking.Opens != nil && !*message.Tracking.Opens && !message.TrackingUnavailable {
			return
		}
	}
	t.Fatal("explicit form setting did not take precedence")
}

func TestMIMEHeaderTrackingPersonalized(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Synthetic\r\nX-Mailgun-Track-Opens: %recipient.flag%\r\n\r\nBody"
	fields := []testField{textField("to", "alice@example.test, bob@example.test"), {name: "message", data: []byte(raw)}, textField("recipient-variables", `{"alice@example.test":{"flag":"yes"},"bob@example.test":{"flag":"no"}}`)}
	response := requestPersonalizedMIME(t, h, fields, h.env, h.writer)
	if response.Code != http.StatusOK {
		t.Fatalf("capture got %d: %s", response.Code, response.Body.String())
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || message.Tracking == nil || message.Tracking.Opens == nil || message.TrackingUnavailable || *message.Tracking.Opens != (message.To[0].Address == "alice@example.test") {
			t.Fatalf("recipient tracking wrong: %+v %v", message, err)
		}
	}
}
