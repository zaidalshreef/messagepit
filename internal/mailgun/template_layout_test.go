package mailgun

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMultipartAndSMTPLayoutVersions(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			layoutInput := storage.EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Old {{{ @content }}}", HTML: "<main>{{{ @content }}}</main>"}
			layout, err := storage.CreateEmailTemplate(h.actor, h.env, layoutInput)
			if err != nil {
				t.Fatal(err)
			}
			item, err := storage.CreateEmailTemplate(h.actor, h.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Dear {{name}}", HTML: "<b>{{name}}</b>", LayoutID: layout.ID})
			if err != nil {
				t.Fatal(err)
			}
			layoutInput.Text, layoutInput.HTML = "New {{{ @content }}}", "<article>{{{ @content }}}</article>"
			if _, err := storage.UpdateEmailTemplate(h.actor, h.env, layout.ID, layout.Revision, layoutInput); err != nil {
				t.Fatal(err)
			}
			for _, fields := range [][]testField{templateFields("welcome"), append(templateFields("welcome"), textField("t:version", "1"))} {
				if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
					t.Fatalf("template request returned %d: %s", w.Code, w.Body.String())
				}
			}
			seen := map[string]bool{}
			for _, summary := range h.captures() {
				message, err := storage.ReadMessage(summary.ID)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(message.Text, "New Dear Synthetic") && strings.Contains(message.HTML, "<article><b>Synthetic</b></article>") {
					seen["current"] = true
				}
				if strings.Contains(message.Text, "Old Dear Synthetic") && strings.Contains(message.HTML, "<main><b>Synthetic</b></main>") {
					seen["version"] = true
				}
			}
			if !seen["current"] || !seen["version"] {
				t.Fatalf("expected current and historical layouts, got %v", seen)
			}
			if w := h.request(templateFields("shell"), h.env, h.writer); w.Code != http.StatusBadRequest {
				t.Fatalf("direct layout send returned %d", w.Code)
			}
			header := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"Ali\"}\r\n"
			var batch MIMETemplateBatch
			remaining := storage.MaxEmailBatchBytes
			raw, changed, err := batch.RenderSMTP(context.Background(), h.env, templateMIMEMessage(header), storage.MaxEmailBatchBytes, nil, &remaining)
			if err != nil || !changed {
				t.Fatalf("SMTP versioned layout failed: %v", err)
			}
			envelope, err := mimeparser.New().ReadEnvelope(bytes.NewReader(raw))
			if err != nil || !strings.Contains(envelope.Text, "Old Dear Ali") {
				t.Fatalf("SMTP layout did not preserve historical content: %v", err)
			}
			if item.LayoutID != layout.ID {
				t.Fatal("template layout identity changed")
			}
		})
	}
}
