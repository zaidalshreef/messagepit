package mailgun

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMailboxIdentityBlindRecipients(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"multipart", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				var request func([]testField, string) *httptest.ResponseRecorder
				var fields []testField
				if format == "multipart" {
					fields = []testField{textField("from", "sender@example.test"), textField("to", "User@example.test"), textField("bcc", `user@example.test, σ@example.test, ς@example.test, "Box@tag"@example.test, "box@tag"@example.test, User@EXAMPLE.test, user@EXAMPLE.test`), textField("subject", "Synthetic"), textField("text", "Body")}
					request = func(f []testField, secret string) *httptest.ResponseRecorder { return h.request(f, h.env, secret) }
				} else {
					fields = []testField{textField("to", `User@example.test, user@example.test, σ@example.test, ς@example.test, "Box@tag"@example.test, "box@tag"@example.test, User@EXAMPLE.test, user@EXAMPLE.test`), {name: "message", data: []byte("From: sender@example.test\r\nTo: User@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
					request = func(f []testField, secret string) *httptest.ResponseRecorder {
						return requestPersonalizedMIME(t, h, f, h.env, secret)
					}
				}
				if mode == "local" {
					if w := request(fields, h.viewer); w.Code != http.StatusUnauthorized || len(batchCaptures(t, h)) != 0 {
						t.Fatal("viewer captured a message")
					}
				}
				if w := request(fields, h.writer); w.Code != http.StatusOK {
					t.Fatalf("valid request returned %d: %s", w.Code, w.Body.String())
				}
				items := batchCaptures(t, h)
				if len(items) != 1 {
					t.Fatalf("got %d captures", len(items))
				}
				message, err := storage.ReadMessage(items[0].ID)
				if err != nil || len(message.To) != 1 {
					t.Fatalf("read message: %v", err)
				}
				var actual []string
				for _, address := range message.Bcc {
					actual = append(actual, address.Address)
				}
				sort.Strings(actual)
				want := []string{"Box@tag@example.test", "box@tag@example.test", "user@example.test", "ς@example.test", "σ@example.test"}
				sort.Strings(want)
				if !reflect.DeepEqual(actual, want) {
					t.Fatalf("blind recipients = %q, want %q", actual, want)
				}
				raw, err := storage.GetMessageRaw(items[0].ID)
				if err != nil || bytes.Contains(bytes.ToLower(raw), []byte("bcc:")) || bytes.Contains(raw, []byte("user@example.test")) {
					t.Fatal("blind recipient appeared in raw message")
				}
			})
		}
	}
}

func TestMailboxIdentityPersonalizedRecipients(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"multipart", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				variables := `{"User@EXAMPLE.test":{"name":"Upper"},"user@example.test":{"name":"Lower"},"σ@example.test":{"name":"Sigma"},"ς@example.test":{"name":"Final"}}`
				var request func([]testField) *httptest.ResponseRecorder
				var fields []testField
				if format == "multipart" {
					fields = []testField{textField("from", "sender@example.test"), textField("to", "User@example.test, user@example.test, σ@example.test, ς@example.test, User@EXAMPLE.test"), textField("bcc", "USER@example.test"), textField("subject", "Hello %recipient.name%"), textField("text", "Body"), textField("recipient-variables", variables)}
					request = func(f []testField) *httptest.ResponseRecorder { return h.request(f, h.env, h.writer) }
				} else {
					fields = []testField{textField("to", "User@example.test, user@example.test, σ@example.test, ς@example.test, User@EXAMPLE.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: %recipient%\r\nBcc: USER@example.test\r\nSubject: Hello %recipient.name%\r\n\r\nBody")}, textField("recipient-variables", variables)}
					request = func(f []testField) *httptest.ResponseRecorder {
						return requestPersonalizedMIME(t, h, f, h.env, h.writer)
					}
				}
				invalid := append([]testField(nil), fields...)
				invalid[len(invalid)-1] = textField("recipient-variables", `{"User@example.test":{"name":"One"},"User@EXAMPLE.test":{"name":"Duplicate"}}`)
				if w := request(invalid); w.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
					t.Fatal("duplicate key did not reject atomically")
				}
				if w := request(fields); w.Code != http.StatusOK {
					t.Fatalf("valid request returned %d: %s", w.Code, w.Body.String())
				}
				items := batchCaptures(t, h)
				if len(items) != 4 {
					t.Fatalf("got %d captures, want four", len(items))
				}
				want := map[string]string{"User@example.test": "Upper", "user@example.test": "Lower", "σ@example.test": "Sigma", "ς@example.test": "Final"}
				for _, item := range items {
					message, err := storage.ReadMessage(item.ID)
					if err != nil || len(message.To) != 1 || len(message.Bcc) != 1 {
						t.Fatalf("missing personalized recipient: %v", err)
					}
					address := message.To[0].Address
					name, ok := want[address]
					if !ok || message.Subject != "Hello "+name || message.Bcc[0].Address != "USER@example.test" {
						t.Fatalf("incorrect recipient data for %q", address)
					}
					delete(want, address)
					raw, err := storage.GetMessageRaw(item.ID)
					if err != nil || strings.Contains(string(raw), "USER@example.test") {
						t.Fatal("blind recipient appeared in raw message")
					}
				}
				if len(want) != 0 {
					t.Fatalf("missing recipients: %v", want)
				}
			})
		}
	}
}
