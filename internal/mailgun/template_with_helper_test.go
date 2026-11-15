package mailgun

import (
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMultipartTemplateObjectContext(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			h.add(storage.EmailTemplate{Name: "Receipt", Reference: "context-receipt", Subject: "Receipt {{#with user}}{{name}}{{else}}visitor{{/with}}",
				Text: "{{#with user}}{{this.name}} from {{city}}{{else}}No user{{/with}}", HTML: "{{#with user}}<b>{{this.name}}</b>{{else}}<i>No user</i>{{/with}}"})
			fields := func(model string) []testField {
				return []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"),
					textField("template", "context-receipt"), textField("t:variables", model)}
			}
			if mode == "local" {
				if w := h.request(fields(`{"user":{"name":"<علي>"}}`), h.env, h.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer created capture: %d", w.Code)
				}
				if w := h.request(fields(`{"user":{"name":"<علي>"}}`), h.other, h.otherWriter); w.Code != http.StatusBadRequest {
					t.Fatalf("other environment used template: %d", w.Code)
				}
			} else if w := h.request(fields(`{"user":{"name":"<علي>"}}`), h.other, ""); w.Code != http.StatusBadRequest {
				t.Fatalf("other environment used template: %d", w.Code)
			}
			if w := h.request(fields(`{"user":[]}`), h.env, h.writer); w.Code != http.StatusBadRequest || len(h.captures()) != 0 {
				t.Fatalf("non-object model created a capture: %d", w.Code)
			}
			if w := h.request(fields(`{"city":"Riyadh","user":{"name":"<علي>"},"unused":"private-model-data"}`), h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("valid model returned %d", w.Code)
			}
			items := h.captures()
			if len(items) != 1 {
				t.Fatal("expected one capture")
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Subject != "Receipt <علي>" || message.Text != "<علي> from Riyadh" || !strings.Contains(message.HTML, "<b>&lt;علي&gt;</b>") {
				t.Fatal("captured template rendered incorrectly")
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || strings.Contains(string(raw), "private-model-data") {
				t.Fatal("template-only data entered raw MIME")
			}
			if w := h.request(fields(`{}`), h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("fallback did not recover: %d", w.Code)
			}
			if other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 100); err != nil || len(other) != 0 {
				t.Fatal("capture crossed environments")
			}
		})
	}
}
