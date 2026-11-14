package mailgun

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"reflect"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func requestPersonalizedMIME(t *testing.T, h *templateHarness, fields []testField, env, secret string) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := testMultipart(t, fields)
	r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages.mime", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	if env != "" {
		r.Header.Set("X-DevLab-Environment", env)
	}
	if secret != "" {
		r.SetBasicAuth("api", secret)
	}
	w := httptest.NewRecorder()
	CreateMIMEMessage(w, r)
	return w
}

func TestMIMERecipientVariables(t *testing.T) {
	h := newTemplateHarness(t, "open")
	attachment := []byte("%recipient.name% is an attachment\x00\xff")
	text := base64.StdEncoding.EncodeToString([]byte("Hello %recipient.name% from %recipient.city%"))
	raw := fmt.Sprintf("From: sender@example.test\r\nTo: %%recipient%%\r\nCc: copy@example.test\r\nBcc: blind@example.test, copy@example.test\r\nSubject: Welcome %%recipient.name%%\r\nX-Synthetic: ID %%recipient.id%%\r\nMessage-ID: <synthetic-batch@example.test>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\nPreamble remains\r\n--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n--inner\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--inner\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n<p>Hello =25recipient.name=25</p>\r\n--inner--\r\n--outer\r\nContent-Type: text/plain; name=fixture.txt\r\nContent-Disposition: attachment; filename=fixture.txt\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--outer--\r\nEpilogue remains\r\n", text, base64.StdEncoding.EncodeToString(attachment))
	fields := []testField{
		textField("to", "alice@example.test, bob@example.test"),
		{name: "message", filename: "message.eml", contentType: "message/rfc822", data: []byte(raw)},
		textField("recipient-variables", `{"alice@example.test":{"name":"Alice","city":"Riyadh","id":1,"private":"alice-unused"},"bob@example.test":{"name":"Bob","city":"Jeddah","id":2,"private":"bob-unused"}}`),
		textField("o:tag", "mime-batch"), textField("h:X-Form", "Form %recipient.id%"), textField("h:X-Form", "Again %recipient.name%"),
	}
	w := requestPersonalizedMIME(t, h, fields, h.env, "")
	if w.Code != http.StatusOK {
		t.Fatalf("personalized MIME returned %d: %s", w.Code, w.Body.String())
	}
	items := h.captures()
	if len(items) != 2 {
		t.Fatalf("expected two captures, got %d", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Cc) != 1 || len(message.Bcc) != 1 || len(message.Attachments) != 1 || len(message.Tags) != 1 {
			t.Fatalf("personalized MIME lost envelope data or attachment: %v", err)
		}
		name, city, other, id := "Alice", "Riyadh", "bob@example.test", "1"
		if message.To[0].Address == "bob@example.test" {
			name, city, other, id = "Bob", "Jeddah", "alice@example.test", "2"
		}
		if message.Subject != "Welcome "+name || !strings.Contains(message.Text, "Hello "+name+" from "+city) || !strings.Contains(message.HTML, "Hello "+name) || message.MessageID != "synthetic-batch@example.test" {
			t.Fatal("personalized MIME content was incorrect")
		}
		part, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
		if err != nil || !bytes.Equal(part.Content, attachment) {
			t.Fatal("attachment content was changed")
		}
		stored, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(stored, []byte(other)) || bytes.Contains(stored, []byte("blind@example.test")) || bytes.Contains(stored, []byte("alice-unused")) || bytes.Contains(stored, []byte("bob-unused")) || !bytes.Contains(stored, []byte("Preamble remains")) || !bytes.Contains(stored, []byte("Epilogue remains")) {
			t.Fatal("personalized MIME leaked recipients or lost preserved content")
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(stored))
		if err != nil || parsed.Header.Get("X-Synthetic") != "ID "+id || !reflect.DeepEqual(parsed.Header["X-Form"], []string{"Form " + id, "Again " + name}) {
			t.Fatal("personalized original or repeated form headers were not preserved")
		}
	}
}
