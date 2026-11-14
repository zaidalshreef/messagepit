package mailgun

import (
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMIMEHeaderTagsCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Tag: shared\r\nX-Mailgun-Tag: header\r\n\r\nBody"
			fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}, textField("o:tag", "shared"), textField("o:tag", "form")}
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
			if err != nil || message.CaptureTagsUnavailable || len(message.Tags) != 3 || !slices.Contains(message.Tags, "shared") || !slices.Contains(message.Tags, "header") || !slices.Contains(message.Tags, "form") {
				t.Fatalf("tags wrong: %+v %v", message, err)
			}
			stored, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(stored), "X-Mailgun-Tag: header") {
				t.Fatal("original header missing")
			}
			verifyCapturedTagFilter(t, mode, h.env, h.other, items[0].ID, "header")
		})
	}
}

func TestMIMEHeaderTagsPersonalized(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Synthetic\r\nX-Mailgun-Tag: run-%recipient.name%\r\n\r\nBody"
	fields := append(mimeBatchFields(raw), textField("o:tag", "common"))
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
		if err != nil || len(message.To) != 1 || len(message.Tags) != 2 || message.CaptureTagsUnavailable {
			t.Fatalf("capture wrong: %+v %v", message, err)
		}
		name := "Alice"
		if message.To[0].Address == "bob@example.test" {
			name = "Bob"
		}
		if !slices.Contains(message.Tags, "common") || !slices.Contains(message.Tags, "run-"+name) {
			t.Fatalf("recipient tag missing: %v", message.Tags)
		}
	}
}

func TestMIMEHeaderTagsInvalidDoesNotReject(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Tag: \r\n\r\nBody"
	fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}, textField("o:tag", "form")}
	response := requestPersonalizedMIME(t, h, fields, h.env, h.writer)
	if response.Code != http.StatusOK {
		t.Fatalf("invalid header rejected capture: %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 1 {
		t.Fatalf("got %d captures", len(items))
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || !message.CaptureTagsUnavailable || len(message.Tags) != 1 || message.Tags[0] != "form" {
		t.Fatalf("invalid header lost the warning or valid tag: %+v %v", message, err)
	}
}

func TestMIMEHeaderTagsFallbackAndBudget(t *testing.T) {
	for _, tc := range []struct {
		name      string
		headers   mail.Header
		available int
	}{
		{"invalid", mail.Header{"X-Mailgun-Tag": {"valid", " "}}, storage.MaxEmailBatchBytes},
		{"too many", mail.Header{"X-Mailgun-Tag": {"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}, storage.MaxEmailBatchBytes},
		{"budget", mail.Header{"X-Mailgun-Tag": {"more"}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := storage.EmailCapture{Body: []byte("body"), Tags: []string{"form"}}
			if tc.name == "budget" {
				tc.available = storage.EmailCaptureWeight(capture)
			}
			addMIMEHeaderTags(&capture, tc.headers, tc.available)
			if !capture.CaptureTagsUnavailable || len(capture.Tags) != 1 || capture.Tags[0] != "form" {
				t.Fatalf("fallback lost form tags: %+v", capture)
			}
		})
	}
	capture := storage.EmailCapture{Body: []byte("body"), Tags: []string{"form"}}
	addMIMEHeaderTags(&capture, mail.Header{}, 0)
	if capture.CaptureTagsUnavailable {
		t.Fatal("absent headers produced a warning")
	}
}
