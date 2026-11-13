package mailgun

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRecipientVariablesCapture(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := []testField{
		textField("from", "sender@example.test"),
		textField("to", "Alice <alice@example.test>, Bob <bob@example.test>"),
		textField("cc", "copy@example.test"), textField("bcc", "blind@example.test"),
		textField("subject", "Hello %recipient.name%"),
		textField("text", "Welcome %recipient.name%, ID %recipient.id%"),
		textField("html", "<p>Welcome %recipient.name%</p>"),
		textField("recipient-variables", `{"alice@example.test":{"name":"Alice","id":1,"unused":"alice-private"},"bob@example.test":{"name":"Bob","id":2,"unused":"bob-private"}}`),
		textField("v:identifier", "%recipient.id%"), textField("h:X-Campaign", "member-%recipient.id%"),
		textField("o:tag", "batch"),
		{name: "attachment", filename: "report.txt", contentType: "text/plain", data: []byte("synthetic")},
	}
	response := h.request(fields, h.env, "")
	if response.Code != http.StatusOK {
		t.Fatalf("personalized batch returned %d: %s", response.Code, response.Body.String())
	}
	var result struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(response.Body.Bytes(), &result) != nil || result.ID == "" {
		t.Fatal("batch response has no message ID")
	}
	items := h.captures()
	if len(items) != 2 {
		t.Fatalf("got %d captures, want two", len(items))
	}
	seen := make(map[string]bool)
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Cc) != 1 || len(message.Bcc) != 1 || len(message.Attachments) != 1 || len(message.Tags) != 1 || strings.Trim(result.ID, "<>") != message.MessageID {
			t.Fatalf("recipient or capture details are incorrect: %v", err)
		}
		address := message.To[0].Address
		name, id, other := "Alice", "1", "bob@example.test"
		if address == "bob@example.test" {
			name, id, other = "Bob", "2", "alice@example.test"
		} else if address != "alice@example.test" {
			t.Fatalf("unexpected recipient %s", address)
		}
		seen[address] = true
		if message.Subject != "Hello "+name || !strings.Contains(message.Text, "Welcome "+name+", ID "+id) || !strings.Contains(message.HTML, "Welcome "+name) || message.CaptureMetadata["identifier"] != id {
			t.Fatal("recipient-specific content or metadata is incorrect")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("blind@example.test")) || bytes.Contains(raw, []byte("alice-private")) || bytes.Contains(raw, []byte("bob-private")) || !bytes.Contains(raw, []byte("X-Campaign: member-"+id)) {
			t.Fatal("raw MIME contains another recipient, private data, or an incorrect custom header")
		}
	}
	if len(seen) != 2 {
		t.Fatal("each recipient must have its own capture")
	}
}
