package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
)

func mimeBatchFields(raw string) []testField {
	return []testField{
		textField("to", "alice@example.test, bob@example.test"),
		{name: "message", filename: "message.eml", data: []byte(raw)},
		textField("recipient-variables", `{"alice@example.test":{"name":"Alice","city":"Riyadh"},"bob@example.test":{"name":"Bob","city":"Jeddah"}}`),
	}
}

func TestMIMERecipientHeaderPrecedenceAndScope(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			subject := mime.BEncoding.Encode("utf-8", "مرحبا %recipient.name%")
			raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: " + subject + "\r\n" +
				"X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"علي\",\"private\":\"header-only\"},\r\n {\"unused\":\"broken\"}}\r\n" +
				"Content-Type: text/plain; charset=iso-8859-1\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nCaf=E9 %recipient.name% in %recipient.city%"
			// Fold between object members, preserving a valid JSON dictionary.
			raw = strings.Replace(raw, `{"unused":"broken"}`, `"bob@example.test":{"name":"Bob header"}`, 1)
			fields := mimeBatchFields(raw)
			if mode == "local" {
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("header precedence returned %d: %s", w.Code, w.Body.String())
			}
			items := batchCaptures(t, h)
			if len(items) != 2 {
				t.Fatal("header batch did not create two captures")
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("invalid personalized header capture")
				}
				name, city, other := "علي", "Riyadh", "bob@example.test"
				if message.To[0].Address == "bob@example.test" {
					name, city, other = "Bob header", "Jeddah", "alice@example.test"
				}
				if message.Subject != "مرحبا "+name || !strings.Contains(message.Text, "Café "+name+" in "+city) {
					t.Fatal("MIME header precedence, charset or encoded subject failed")
				}
				stored, err := storage.GetMessageRaw(item.ID)
				if err != nil || strings.Contains(strings.ToLower(string(stored)), "x-mailgun-recipient-variables") || strings.Contains(string(stored), "header-only") || strings.Contains(string(stored), other) {
					t.Fatal("recipient header or another To recipient leaked")
				}
			}
			if mode == "local" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 0)
				if err != nil || len(other) != 0 {
					t.Fatal("MIME batch escaped its environment")
				}
			}
		})
	}
}

func TestMIMERecipientEventHeaderKeepsJSONStringsAndNumbers(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n" +
				"X-SMTPAPI: {\"category\":\"%recipient.name%\",\"unique_args\":{\"city\":\"\\u0025recipient.city\\u0025\",\"encoded\":\"=?UTF-8?Q?literal?=\",\"number\":9007199254740993}}\r\n\r\nSynthetic\r\n"
			if w := requestPersonalizedMIME(t, h, mimeBatchFields(raw), h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("personalized event header returned %d", w.Code)
			}
			items := batchCaptures(t, h)
			if len(items) != 2 {
				t.Fatalf("got %d captures, want 2", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("personalized MIME capture was unreadable")
				}
				name, city := "Alice", "Riyadh"
				if message.To[0].Address == "bob@example.test" {
					name, city = "Bob", "Jeddah"
				}
				stored, err := storage.GetMessageRaw(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := mail.ReadMessage(bytes.NewReader(stored))
				if err != nil {
					t.Fatal(err)
				}
				var event struct {
					Category string                     `json:"category"`
					Args     map[string]json.RawMessage `json:"unique_args"`
				}
				if json.Unmarshal([]byte(parsed.Header.Get("X-SMTPAPI")), &event) != nil {
					t.Fatal("personalized event header was not valid JSON")
				}
				var encoded, gotCity string
				if json.Unmarshal(event.Args["encoded"], &encoded) != nil || json.Unmarshal(event.Args["city"], &gotCity) != nil ||
					event.Category != name || gotCity != city || encoded != "=?UTF-8?Q?literal?=" || string(event.Args["number"]) != "9007199254740993" {
					t.Fatal("personalization changed a literal string or numeric value")
				}
			}
		})
	}
}

func TestMIMERecipientValidation(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			base := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.city%"
			cases := [][]testField{
				append(mimeBatchFields(base), textField("recipient-variables", `{}`)),
				{textField("to", "alice@example.test"), {name: "message", data: []byte(base)}, textField("recipient-variables", `null`)},
				{textField("to", "alice@example.test"), {name: "message", data: []byte(base)}, textField("recipient-variables", `{"other@example.test":{}}`)},
				{textField("to", "alice@example.test"), {name: "message", data: []byte(base)}, textField("recipient-variables", `{"alice@example.test":{"name":"Alice"}}`)},
				mimeBatchFields(strings.Replace(base, "To: %recipient%", "To: %recipient%\r\nCc: bob@example.test", 1)),
				mimeBatchFields(strings.Replace(base, "To: %recipient%", "To: %recipient%\r\nBcc: bob@example.test", 1)),
				mimeBatchFields(strings.Replace(base, "To: %recipient%", "To: %recipient%\r\nResent-To: other@example.test", 1)),
				mimeBatchFields(strings.Replace(base, "charset=utf-8", "charset=x-invalid-charset", 1)),
				mimeBatchFields(strings.Replace(base, "\r\n\r\nHello", "\r\nContent-Transfer-Encoding: x-invalid\r\n\r\nHello", 1)),
				mimeBatchFields(strings.Replace(base, "\r\n\r\nHello %recipient.city%", "\r\nContent-Transfer-Encoding: base64\r\n\r\n!!!!", 1)),
				mimeBatchFields(strings.Replace(base, "Content-Type: text/plain; charset=utf-8", "Content-Type: multipart/signed; boundary=unsafe", 1)),
				mimeBatchFields(strings.Replace(base, "Subject: Hello %recipient.name%", "Message-ID: <%recipient.name%@example.test>\r\nSubject: Hello", 1)),
				{textField("to", "alice@example.test"), {name: "message", data: []byte(strings.Replace(base, "To: %recipient%", "To: %recipient%\r\nX-Mailgun-Recipient-Variables: not-json", 1))}},
				{textField("to", "alice@example.test"), {name: "message", data: []byte(strings.Replace(base, "Content-Type: text/plain; charset=utf-8", "Content-Type: multipart/mailgun-variables; boundary=unsafe", 1))}},
				mimeBatchFields(strings.Replace(base, "To: %recipient%", "To: %recipient%\r\nX-Mailgun-Recipient-Variables: {}\r\nX-Mailgun-Recipient-Variables: {}", 1)),
			}
			injection := mimeBatchFields(base)
			injection[2] = textField("recipient-variables", `{"alice@example.test":{"name":"Alice","city":"Riyadh"},"bob@example.test":{"name":"bad\r\nBcc: hidden@example.test","city":"Jeddah"}}`)
			cases = append(cases, injection)
			for i, fields := range cases {
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
					t.Fatalf("invalid MIME case %d returned %d or captured a message", i, w.Code)
				}
			}
			if w := requestPersonalizedMIME(t, h, mimeBatchFields(base), h.env, h.writer); w.Code != http.StatusOK || len(batchCaptures(t, h)) != 2 {
				t.Fatal("valid MIME batch did not recover")
			}
		})
	}
}

func TestMIMERecipientFailureRecovery(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.city%"
			fields := mimeBatchFields(raw)
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_second_mime_recipient BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("injected MIME failure returned %d", w.Code)
			}
			want := 0
			if mode == "standalone" {
				want = 1
			}
			if len(batchCaptures(t, h)) != want {
				t.Fatal("unexpected MIME rollback outcome")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_second_mime_recipient`); err != nil {
				t.Fatal(err)
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK || len(batchCaptures(t, h)) != want+2 {
				t.Fatal("MIME batch did not recover")
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_mime_recipient AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, h.token.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusUnauthorized || len(batchCaptures(t, h)) != want+2 {
					t.Fatal("MIME credential revocation did not roll back the batch")
				}
				if _, err := storage.ActiveServiceToken(context.Background(), h.token.ID); err != nil {
					t.Fatal("MIME token revocation was not rolled back")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_mime_recipient`); err != nil {
					t.Fatal(err)
				}
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK || len(batchCaptures(t, h)) != want+4 {
					t.Fatal("MIME batch did not recover after revocation")
				}
			}
		})
	}
}

func TestMIMERecipientMaximumBatch(t *testing.T) {
	h := newTemplateHarness(t, "open")
	variables := make(map[string]map[string]string, 1001)
	for i := 0; i < 1000; i++ {
		variables[fmt.Sprintf("person%04d@example.test", i)] = map[string]string{"id": fmt.Sprint(i)}
	}
	raw, err := json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	fields := []testField{textField("to", "%recipient%"), {name: "message", data: []byte("From: sender@example.test\r\nTo: %recipient%\r\nSubject: Batch %recipient.id%\r\n\r\nSynthetic")}, textField("recipient-variables", string(raw))}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK || len(batchCaptures(t, h)) != 1000 {
		t.Fatalf("1,000 MIME recipients returned %d", w.Code)
	}
	variables["overflow@example.test"] = map[string]string{"id": "overflow"}
	raw, _ = json.Marshal(variables)
	fields[2] = textField("recipient-variables", string(raw))
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 1000 {
		t.Fatal("over-limit MIME recipient map was captured")
	}
}

func TestMIMERecipientHeaderOnlyAndLF(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\nTo: %recipient%\nSubject: Hello %recipient.name%\n" +
		"X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\"},\"bob@example.test\":{\"name\":\"Bob\"}}\n" +
		"Content-Type: text/plain; charset=utf-8\n\nHello %recipient.name%"
	fields := []testField{textField("to", "%recipient%"), {name: "message", data: []byte(raw)}}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK || len(batchCaptures(t, h)) != 2 {
		t.Fatalf("header-only LF MIME batch returned %d", w.Code)
	}
	for _, item := range batchCaptures(t, h) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || !strings.Contains(message.Text, strings.TrimPrefix(item.Subject, "Hello ")) {
			t.Fatal("header-only LF message was not personalized")
		}
		stored, err := storage.GetMessageRaw(item.ID)
		if err != nil || strings.Contains(strings.ToLower(string(stored)), "x-mailgun-recipient-variables") {
			t.Fatal("header-only recipient map was stored")
		}
	}
}

func TestMIMERecipientEmptyCopies(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nCc: \r\nBcc: \r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.city%"
	fields := append(mimeBatchFields(raw), textField("to", " "))
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK || len(batchCaptures(t, h)) != 2 {
		t.Fatalf("empty copy headers returned %d", w.Code)
	}
}

func TestMIMERecipientExtendedFilenameAttachments(t *testing.T) {
	h := newTemplateHarness(t, "open")
	content := []byte("Attachment must retain %recipient.name%")
	encoded := base64.StdEncoding.EncodeToString(content)
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\nContent-Type: multipart/mixed; boundary=files\r\n\r\n" +
		"--files\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.name%\r\n" +
		"--files\r\nContent-Type: text/plain; name*=iso-8859-1'en'Cl%E9.txt\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encoded + "\r\n" +
		"--files\r\nContent-Type: text/plain\r\nContent-Disposition: inline; filename*=iso-8859-1'en'Cl%E9.txt\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encoded + "\r\n--files--\r\n"
	if w := requestPersonalizedMIME(t, h, mimeBatchFields(raw), h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("extended filename MIME batch returned %d", w.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatal("expected two captures")
	}
	for _, item := range items {
		stored, err := storage.GetMessageRaw(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		root, err := mimeparser.New().ReadParts(bytes.NewReader(stored))
		if err != nil || root.FirstChild == nil || root.FirstChild.NextSibling == nil || root.FirstChild.NextSibling.NextSibling == nil {
			t.Fatal("expected the text and two named MIME parts")
		}
		for part := root.FirstChild.NextSibling; part != nil; part = part.NextSibling {
			if !bytes.Equal(part.Content, content) {
				t.Fatal("extended-filename attachment content was personalized")
			}
		}
	}
}

func TestMIMERecipientExpandedLimits(t *testing.T) {
	h := newTemplateHarness(t, "open")
	largeBody := strings.Repeat("%recipient.payload%", 8193)
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Batch\r\n\r\n" + largeBody
	fields := []testField{
		textField("to", "one@example.test"), {name: "message", data: []byte(raw)},
		textField("recipient-variables", `{"one@example.test":{"payload":"`+strings.Repeat("x", 4096)+`"}}`),
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusRequestEntityTooLarge || len(batchCaptures(t, h)) != 0 {
		t.Fatalf("expanded MIME body limit returned %d or left captures", w.Code)
	}
	addresses := make([]string, 10)
	for i := range addresses {
		addresses[i] = fmt.Sprintf("person%d@example.test", i)
	}
	attachment := base64.StdEncoding.EncodeToString(make([]byte, 3<<20))
	raw = "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Batch\r\nContent-Type: multipart/mixed; boundary=big\r\n\r\n" +
		"--big\r\nContent-Type: text/plain\r\n\r\nSynthetic\r\n--big\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=big.bin\r\nContent-Transfer-Encoding: base64\r\n\r\n" + attachment + "\r\n--big--\r\n"
	fields = []testField{textField("to", strings.Join(addresses, ",")), {name: "message", data: []byte(raw)}, textField("recipient-variables", `{}`)}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusRequestEntityTooLarge || len(batchCaptures(t, h)) != 0 {
		t.Fatalf("expanded MIME attachment limit returned %d or left captures", w.Code)
	}
	raw = "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.city%"
	if w := requestPersonalizedMIME(t, h, mimeBatchFields(raw), h.env, ""); w.Code != http.StatusOK || len(batchCaptures(t, h)) != 2 {
		t.Fatal("MIME batch did not recover after a limit error")
	}
}

func TestMIMERecipientBlindAddressLimit(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nBcc: %recipient.long% <blind@example.test>\r\nSubject: Batch\r\n\r\nSynthetic"
	fields := []testField{
		textField("to", "alice@example.test"), {name: "message", data: []byte(raw)},
		textField("recipient-variables", `{"alice@example.test":{"long":"`+strings.Repeat("x", maxAddressBytes+1)+`"}}`),
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
		t.Fatalf("oversized blind address returned %d or was captured", w.Code)
	}
}
