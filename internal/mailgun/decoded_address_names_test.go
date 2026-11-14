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

func TestMultipartDecodedAddressNames(t *testing.T) {
	const bad = `=?UTF-8?Q?Bad=00name?= <bad@example.test>`
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			base := func() []testField {
				return []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Synthetic"), textField("text", "Synthetic")}
			}
			for _, tc := range []struct{ name, field, value string }{
				{"from", "from", bad},
				{"to", "to", `one@example.test, ` + bad},
				{"cc", "cc", bad},
				{"bcc", "bcc", bad},
				{"reply", "h:Reply-To", `reply@example.test, ` + bad},
				{"unicode control", "from", `=?UTF-8?Q?Bad=C2=85name?= <bad@example.test>`},
				{"tab", "to", `=?UTF-8?Q?Bad=09name?= <bad@example.test>`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					fields := base()
					if tc.field == "from" {
						fields[0] = textField(tc.field, tc.value)
					} else if tc.field == "to" {
						fields[1] = textField(tc.field, tc.value)
					} else {
						fields = append(fields, textField(tc.field, tc.value))
					}
					if w := h.request(fields, h.env, h.writer); w.Code != http.StatusBadRequest {
						t.Errorf("decoded control in %s returned %d", tc.field, w.Code)
					}
					if storage.CountTotal() != 0 {
						t.Errorf("decoded control in %s created a capture", tc.field)
					}
				})
			}
			invalid := base()
			invalid[1] = textField("to", bad)
			body, contentType := testMultipart(t, invalid)
			r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set("Content-Type", contentType)
			r.Header.Set("X-DevLab-Validate-Only", "true")
			if mode == "open" {
				r.Header.Set("X-DevLab-Environment", h.env)
			}
			if h.writer != "" {
				r.SetBasicAuth("api", h.writer)
			}
			w := httptest.NewRecorder()
			CreateMessage(w, r)
			if w.Code != http.StatusBadRequest || storage.CountTotal() != 0 {
				t.Errorf("validation-only accepted a decoded control: %d", w.Code)
			}
			future := time.Now().UTC().Add(time.Hour).Format(time.RFC1123Z)
			if w := h.request(append(invalid, textField("o:deliverytime", future)), h.env, h.writer); w.Code != http.StatusBadRequest {
				t.Errorf("scheduled invalid name returned %d", w.Code)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), h.env)
			if err != nil || len(queued) != 0 {
				t.Errorf("invalid name created scheduled work: %v", err)
			}
			if mode == "local" && h.request(invalid, h.env, h.viewer).Code != http.StatusUnauthorized {
				t.Error("viewer bypassed capture authorization")
			}
			if mode != "open" && h.request(invalid, h.env, "incorrect").Code != http.StatusUnauthorized {
				t.Error("invalid credential bypassed capture authorization")
			}
			if storage.CountTotal() != 0 {
				t.Fatal("invalid names created captured messages")
			}

			valid := []testField{
				textField("from", `"Sender, QA" <sender@example.test>`),
				textField("to", `"One, QA" <one@example.test>, =?UTF-8?Q?Two=2C_QA?= <two@example.test>`),
				textField("cc", `"فريق الاختبار" <copy@example.test>`),
				textField("bcc", "blind@example.test"),
				textField("h:Reply-To", "first@example.test, second@example.test"),
				textField("subject", "Named recovery"), textField("text", "Synthetic"),
				textField("v:key", "lower"), textField("v:KEY", "upper"),
			}
			if w := h.request(valid, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("valid named-address retry returned %d", w.Code)
			}
			var items []storage.MessageSummary
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(h.env, 0, 0, 10)
			}
			if err != nil || len(items) != 1 {
				t.Fatalf("valid retry produced %d captures: %v", len(items), err)
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.From == nil || message.From.Name != "Sender, QA" || len(message.To) != 2 || message.To[0].Name != "One, QA" || message.To[1].Name != "Two, QA" || len(message.Cc) != 1 || message.Cc[0].Name != "فريق الاختبار" || len(message.Bcc) != 1 || len(message.ReplyTo) != 2 || message.CaptureMetadata["key"] != "lower" || message.CaptureMetadata["KEY"] != "upper" {
				t.Fatal("valid names, addresses or case-sensitive variables changed")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("capture crossed environments")
				}
			}
			personalized := []testField{
				textField("from", `Sender %recipient.name% <sender@example.test>`),
				textField("to", `User %recipient.name% <one@example.test>`),
				textField("subject", "Personalized"), textField("text", "Hello %recipient.name%"),
				textField("recipient-variables", `{"one@example.test":{"name":"فريق"}}`),
			}
			if w := h.request(personalized, h.env, h.writer); w.Code != http.StatusOK || storage.CountTotal() != 2 {
				t.Fatalf("valid personalized request returned %d", w.Code)
			}
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(h.env, 0, 0, 10)
			}
			found := false
			for _, item := range items {
				if item.Subject != "Personalized" {
					continue
				}
				message, err := storage.ReadMessage(item.ID)
				found = err == nil && message.From != nil && message.From.Name == "Sender فريق" && len(message.To) == 1 && message.To[0].Name == "User فريق"
			}
			if err != nil || !found {
				t.Fatal("valid personalized display names changed")
			}
			scheduled := append(base(), textField("o:deliverytime", future))
			if w := h.request(scheduled, h.env, h.writer); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" {
				t.Fatal("valid scheduled request did not recover")
			}
		})
	}
}
