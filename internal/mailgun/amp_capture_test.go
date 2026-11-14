package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
)

func readAMPAlternatives(t *testing.T, id string) ([]string, []string) {
	t.Helper()
	raw, err := storage.GetMessageRaw(id)
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	mediaType, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	var body io.Reader = message.Body
	if mediaType == "multipart/mixed" {
		part, err := multipart.NewReader(body, params["boundary"]).NextPart()
		if err != nil {
			t.Fatal(err)
		}
		mediaType, params, err = mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}
		body = part
	}
	if mediaType != "multipart/alternative" {
		t.Fatalf("AMP body has type %q, not multipart/alternative", mediaType)
	}
	reader := multipart.NewReader(body, params["boundary"])
	var types, contents []string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		kind, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil || part.Header.Get("Content-Transfer-Encoding") != "base64" {
			t.Fatal("invalid MIME alternative")
		}
		encoded, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(encoded)), ""))
		if err != nil {
			t.Fatal(err)
		}
		types, contents = append(types, kind), append(contents, string(decoded))
	}
	return types, contents
}

func TestMultipartAMPPersonalizationAndValidation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			fields := []testField{
				textField("from", "sender@example.test"), textField("to", "one@example.test, two@example.test"),
				textField("subject", "Personalized AMP"), textField("text", "Plain %recipient.name%"),
				textField("amp-html", "<html amp4email>AMP %recipient.name%</html>"),
				textField("recipient-variables", `{"one@example.test":{"name":"One"},"two@example.test":{"name":"Two"}}`),
			}
			if mode == "local" && h.request(fields, h.env, h.viewer).Code != http.StatusUnauthorized {
				t.Fatal("viewer bypassed capture authorization")
			}
			badUTF8 := append([]testField{}, fields...)
			badUTF8[4] = testField{name: "amp-html", data: []byte{0xff}}
			for _, invalid := range [][]testField{
				append(append([]testField{}, fields...), textField("amp-html", "duplicate")),
				badUTF8,
			} {
				if w := h.request(invalid, h.env, h.writer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid AMP field returned %d", w.Code)
				}
			}
			if storage.CountTotal() != 0 {
				t.Fatal("invalid AMP input created captures")
			}
			body, contentType := testMultipart(t, fields)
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
			if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" || storage.CountTotal() != 0 {
				t.Fatal("AMP validation-only request changed captured messages")
			}
			if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("personalized AMP request returned %d", w.Code)
			}
			var items []storage.MessageSummary
			var err error
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(h.env, 0, 0, 10)
			}
			if err != nil || len(items) != 2 {
				t.Fatalf("personalized AMP captured %d messages: %v", len(items), err)
			}
			seen := map[string]bool{}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("personalized AMP recipient missing")
				}
				name := map[string]string{"one@example.test": "One", "two@example.test": "Two"}[message.To[0].Address]
				types, contents := readAMPAlternatives(t, item.ID)
				if name == "" || !reflect.DeepEqual(types, []string{"text/plain", "text/x-amp-html"}) || !reflect.DeepEqual(contents, []string{"Plain " + name, "<html amp4email>AMP " + name + "</html>"}) {
					t.Fatal("personalized AMP alternatives changed")
				}
				seen[name] = true
			}
			if !seen["One"] || !seen["Two"] {
				t.Fatal("personalized AMP did not retain both recipients")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("AMP capture crossed environments")
				}
			}
		})
	}
}

func TestMultipartAMPPartLimitAndRecovery(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "AMP parts"), textField("text", "Plain"), textField("amp-html", "<html>AMP</html>"), textField("html", "<p>Fallback</p>")}
	for i := 0; i < mimeparser.MaxParts-4; i++ {
		fields = append(fields, testField{name: "attachment", filename: fmt.Sprintf("f%d.txt", i), contentType: "text/plain", data: []byte("x")})
	}
	if w := h.request(fields, h.env, ""); w.Code != http.StatusOK || storage.CountTotal() != 1 {
		t.Fatalf("AMP MIME part limit rejected a valid request: %d", w.Code)
	}
	fields = append(fields, testField{name: "attachment", filename: "too-many.txt", contentType: "text/plain", data: []byte("x")})
	if w := h.request(fields, h.env, ""); w.Code != http.StatusBadRequest || storage.CountTotal() != 1 {
		t.Fatalf("excess AMP parts returned %d or created a capture", w.Code)
	}
	if w := h.request(fields[:6], h.env, ""); w.Code != http.StatusOK || storage.CountTotal() != 2 {
		t.Fatalf("AMP capture did not recover after the part limit: %d", w.Code)
	}
}

func TestMultipartAMPExpansionLimit(t *testing.T) {
	h := newTemplateHarness(t, "open")
	large := strings.Repeat("x", 700000)
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", "one@example.test"),
		textField("subject", "Expanded AMP"), textField("text", "Plain"),
		textField("amp-html", strings.Repeat("%recipient.value%", 50)),
		textField("recipient-variables", `{"one@example.test":{"value":"`+large+`"}}`),
	}
	if w := h.request(fields, h.env, ""); w.Code != http.StatusRequestEntityTooLarge || storage.CountTotal() != 0 {
		t.Fatalf("oversized personalized AMP returned %d or created a capture", w.Code)
	}
}

func TestMultipartAMPWithSavedTemplate(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			h.add(storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Text {{name}}", HTML: "<p>{{name}}</p>"})
			fields := []testField{
				textField("from", "sender@example.test"), textField("to", "one@example.test"),
				textField("template", "welcome"), textField("t:variables", `{"name":"QA"}`),
				textField("amp-html", "<html>Literal {{name}}</html>"),
			}
			oversized := append([]testField{}, fields...)
			oversized[4] = textField("amp-html", strings.Repeat("x", mailtemplate.MaxOutputBytes))
			if w := h.request(oversized, h.env, h.writer); w.Code != http.StatusBadRequest || storage.CountTotal() != 0 {
				t.Fatalf("oversized template AMP returned %d or created a capture", w.Code)
			}
			if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("template AMP retry returned %d", w.Code)
			}
			items := h.captures()
			if len(items) != 1 {
				t.Fatal("template AMP retry was not captured")
			}
			types, contents := readAMPAlternatives(t, items[0].ID)
			if !reflect.DeepEqual(types, []string{"text/plain", "text/x-amp-html", "text/html"}) || !reflect.DeepEqual(contents, []string{"Text QA", "<html>Literal {{name}}</html>", "<p>QA</p>"}) {
				t.Fatal("template fallback or literal AMP content changed")
			}
		})
	}
}

func TestMultipartAMPCapture(t *testing.T) {
	const amp = `<!doctype html><html amp4email><body>AMP فريق</body></html>`
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			fields := []testField{
				textField("from", "sender@example.test"), textField("to", "one@example.test"),
				textField("subject", "AMP message"), textField("text", "Plain fallback"),
				textField("amp-html", amp), textField("html", "<p>HTML fallback</p>"),
				{name: "attachment", filename: "note.txt", contentType: "text/plain", data: []byte("attachment")},
			}
			if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("AMP request returned %d", w.Code)
			}
			var items []storage.MessageSummary
			var err error
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(h.env, 0, 0, 10)
			}
			if err != nil || len(items) != 1 {
				t.Fatalf("AMP capture count %d: %v", len(items), err)
			}
			types, contents := readAMPAlternatives(t, items[0].ID)
			if !reflect.DeepEqual(types, []string{"text/plain", "text/x-amp-html", "text/html"}) || !reflect.DeepEqual(contents, []string{"Plain fallback", amp, "<p>HTML fallback</p>"}) {
				t.Fatal("AMP MIME order or content changed")
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.AMPSource == nil || *message.AMPSource != amp || message.AMPSourceUnavailable || message.HTML != "<p>HTML fallback</p>" || strings.Contains(message.HTML, "AMP فريق") || !strings.Contains(message.Text, "Plain fallback") || len(message.Attachments) != 1 {
				t.Fatal("AMP was rendered as the normal fallback or the attachment was lost")
			}
		})
	}
}

func TestMultipartAMPOnlyAndScheduling(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "AMP scheduled"), textField("amp-html", "<html amp4email>AMP only</html>")}
			due := time.Now().UTC().Add(time.Hour).Format(time.RFC1123Z)
			response := h.request(append(fields, textField("o:deliverytime", due)), h.env, h.writer)
			if response.Code != http.StatusOK || response.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" || storage.CountTotal() != 0 {
				t.Fatalf("scheduled AMP request returned %d", response.Code)
			}
			items, err := storage.ListScheduledEmails(context.Background(), h.env)
			if err != nil || len(items) != 1 {
				t.Fatal("scheduled AMP message not queued")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due=? WHERE ID=?`, time.Now().Add(-time.Second).UnixMilli(), items[0].ID); err != nil {
				db.Close()
				t.Fatal(err)
			}
			db.Close()
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(8 * time.Second)
			for storage.CountTotal() != 1 {
				if time.Now().After(deadline) {
					t.Fatal("scheduled AMP message did not release")
				}
				time.Sleep(50 * time.Millisecond)
			}
			var captures []storage.MessageSummary
			if mode == "standalone" {
				captures, err = storage.List(0, 0, 10)
			} else {
				captures, err = storage.ListEnvironmentMessages(h.env, 0, 0, 10)
			}
			if err != nil || len(captures) != 1 {
				t.Fatal("released AMP capture not found")
			}
			types, contents := readAMPAlternatives(t, captures[0].ID)
			if !reflect.DeepEqual(types, []string{"text/plain", "text/x-amp-html"}) || !reflect.DeepEqual(contents, []string{"", "<html amp4email>AMP only</html>"}) {
				t.Fatal("scheduled AMP MIME or empty fallback changed")
			}
			message, err := storage.ReadMessage(captures[0].ID)
			if err != nil || message.AMPSource == nil || *message.AMPSource != "<html amp4email>AMP only</html>" || message.AMPSourceUnavailable {
				t.Fatal("scheduled AMP source was not inspectable")
			}
		})
	}
}
