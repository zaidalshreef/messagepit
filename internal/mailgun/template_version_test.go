package mailgun

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestTemplateVersionSelection(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			input := storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "First {{name}}", Text: "First {{name}}", HTML: "<p>First {{name}}</p>"}
			item, err := storage.CreateEmailTemplate(h.actor, h.env, input)
			if err != nil {
				t.Fatal(err)
			}
			input.Subject, input.Text, input.HTML = "Second {{name}}", "Second {{name}}", "<p>Second {{name}}</p>"
			if _, err := storage.UpdateEmailTemplate(h.actor, h.env, item.ID, item.Revision, input); err != nil {
				t.Fatal(err)
			}
			old := append(templateFields("welcome"), textField("t:version", "1"))
			if w := h.request(old, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("old version returned %d: %s", w.Code, w.Body.String())
			}
			if w := h.request(templateFields("welcome"), h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("current version returned %d", w.Code)
			}
			subjects := map[string]bool{}
			for _, capture := range h.captures() {
				subjects[capture.Subject] = true
			}
			if !subjects["First Synthetic"] || !subjects["Second Synthetic"] {
				t.Fatalf("wrong selected versions: %v", subjects)
			}
			count := len(h.captures())
			for _, version := range []string{"", "0", "01", "-1", "v1", "999999999999999999999", "3"} {
				if w := h.request(append(templateFields("welcome"), textField("t:version", version)), h.env, h.writer); w.Code != http.StatusBadRequest || len(h.captures()) != count {
					t.Fatalf("version %q returned %d or created capture", version, w.Code)
				}
			}
			if w := h.request(append(old, textField("t:version", "2")), h.env, h.writer); w.Code != http.StatusBadRequest {
				t.Fatal("duplicate version accepted")
			}
			withoutTemplate := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Subject"), textField("text", "Body"), textField("t:version", "1")}
			if w := h.request(withoutTemplate, h.env, h.writer); w.Code != http.StatusBadRequest {
				t.Fatal("version without template accepted")
			}
			if mode == "local" {
				if w := h.request(old, h.env, h.viewer); w.Code != http.StatusUnauthorized {
					t.Fatal("viewer sent a template")
				}
				if w := h.request(old, h.other, h.otherWriter); w.Code != http.StatusBadRequest {
					t.Fatal("version crossed environments")
				}
			}
		})
	}
}

func TestMIMETemplateVersionSelection(t *testing.T) {
	h := newTemplateHarness(t, "open")
	input := storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "First {{name}}", HTML: "<p>First {{name}}</p>"}
	item, err := storage.CreateEmailTemplate(h.actor, h.env, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Text, input.HTML = "Second {{name}}", "<p>Second {{name}}</p>"
	if _, err := storage.UpdateEmailTemplate(h.actor, h.env, item.ID, item.Revision, input); err != nil {
		t.Fatal(err)
	}
	header := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"Ali\"}\r\n"
	fields := []testField{textField("to", "one@example.test"), {name: "message", data: templateMIMEMessage(header)}}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("versioned MIME returned %d: %s", w.Code, w.Body.String())
	}
	items := h.captures()
	if len(items) != 1 {
		t.Fatal("missing MIME capture")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || !strings.Contains(message.Text, "First Ali") || strings.Contains(message.Text, "Second") {
		t.Fatal("MIME did not use selected version")
	}
	raw, err := storage.GetMessageRaw(items[0].ID)
	if err != nil || strings.Contains(strings.ToLower(string(raw)), "x-mailgun-template-version") {
		t.Fatal("template version header was stored")
	}
	batchHeader := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"%recipient.name%\"}\r\n"
	batchFields := []testField{
		textField("to", "alice@example.test, bob@example.test"),
		{name: "message", data: templateMIMEMessage(batchHeader)},
		textField("recipient-variables", `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`),
	}
	if w := requestPersonalizedMIME(t, h, batchFields, h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("versioned MIME batch returned %d: %s", w.Code, w.Body.String())
	}
	items = h.captures()
	if len(items) != 3 {
		t.Fatalf("expected three captures, got %d", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !strings.Contains(message.Text, "First ") || strings.Contains(message.Text, "Second ") {
			t.Fatal("batch did not preserve the selected version")
		}
	}
	var batch MIMETemplateBatch
	remaining := storage.MaxEmailBatchBytes
	if _, _, err := batch.RenderSMTP(context.Background(), h.env, templateMIMEMessage(header), storage.MaxEmailBatchBytes, nil, &remaining); err != nil {
		t.Fatalf("SMTP version: %v", err)
	}
	otherHeader := strings.Replace(header, "Version: 1", "Version: 2", 1)
	if _, _, err := batch.RenderSMTP(context.Background(), h.env, templateMIMEMessage(otherHeader), storage.MaxEmailBatchBytes, nil, &remaining); !errors.Is(err, ErrMIMETemplateInvalid) {
		t.Fatalf("mixed versions in batch: %v", err)
	}
	for _, invalid := range []string{
		"X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 01\r\n",
		"X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 3\r\n",
		"X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Version: 2\r\n",
		"X-Mailgun-Template-Version: 1\r\n",
	} {
		if _, _, err := RenderMIMETemplate(context.Background(), h.env, templateMIMEMessage(invalid)); !errors.Is(err, ErrMIMETemplateInvalid) {
			t.Fatalf("invalid header accepted: %v", err)
		}
	}
}
