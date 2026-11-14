package mailgun

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/mail"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMIMEApplicationMetadata(t *testing.T) {
	h := newTemplateHarness(t, "open")
	name := `Alice", "forged":"yes" \\ مرحبا`
	variables, err := json.Marshal(map[string]map[string]string{
		"alice@example.test": {"name": name, "id": "101"},
		"bob@example.test":   {"name": "Bob", "id": "202"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := "From: sender@example.test\r\nTo: alice@example.test, bob@example.test\r\n" +
		"Subject: Synthetic metadata\r\nX-Mailgun-Variables: {\"header\":\"%recipient.name%\",\"enabled\":true,\"nested\":{\"value\":\"\\u0025recipient.name\\u0025\"},\"number\":9007199254740993}\r\n\r\nSynthetic body"
	fields := []testField{
		textField("to", "alice@example.test, bob@example.test"),
		{name: "message", data: []byte(raw)},
		textField("recipient-variables", string(variables)),
		textField("v:case-id", "%recipient.id%"),
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("personalized MIME metadata returned %d: %s", w.Code, w.Body.String())
	}
	items := h.captures()
	if len(items) != 2 {
		t.Fatalf("got %d captures, want two", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("could not read individual capture")
		}
		wantName, wantID := name, "101"
		if strings.EqualFold(message.To[0].Address, "bob@example.test") {
			wantName, wantID = "Bob", "202"
		}
		if message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 5 || message.CaptureMetadata["header"] != wantName || message.CaptureMetadata["case-id"] != wantID || message.CaptureMetadata["enabled"] != "true" {
			t.Fatalf("incorrect personalized metadata: %+v", message.CaptureMetadata)
		}
		var nested map[string]string
		if message.CaptureMetadata["number"] != "9007199254740993" || json.Unmarshal([]byte(message.CaptureMetadata["nested"]), &nested) != nil || nested["value"] != wantName {
			t.Fatal("nested strings or JSON number changed during personalization")
		}
		stored, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(stored, []byte("X-Mailgun-Recipient-Variables")) {
			t.Fatal("private recipient map was retained")
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(stored))
		if err != nil {
			t.Fatal(err)
		}
		for _, source := range parsed.Header["X-Mailgun-Variables"] {
			decoded, err := mailadapter.DecodeMIMEHeader(source)
			var value map[string]json.RawMessage
			if err != nil || json.Unmarshal([]byte(decoded), &value) != nil {
				t.Fatal("personalized raw metadata is not valid JSON")
			}
		}
	}
}
