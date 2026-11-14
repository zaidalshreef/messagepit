package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func variableContainer(t *testing.T, variables, inner string) []byte {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	jsonHeader := textproto.MIMEHeader{"Content-Type": {"application/json"}, "Content-Transfer-Encoding": {"base64"}}
	jsonPart, err := writer.CreatePart(jsonHeader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jsonPart.Write([]byte(base64.StdEncoding.EncodeToString([]byte(variables)))); err != nil {
		t.Fatal(err)
	}
	messagePart, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {"message/rfc822"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := messagePart.Write([]byte(inner)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return append([]byte("Received: from transport.example.test by local.example.test\r\nFrom: outer@example.test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mailgun-variables; boundary="+writer.Boundary()+"\r\n\r\n"), body.Bytes()...)
}

func TestMIMERecipientVariableContainerRejectsInvalidInput(t *testing.T) {
	inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.name%\r\n"
	variables := `{"alice@example.test":{"name":"Alice"}}`
	valid := variableContainer(t, variables, inner)
	message, err := mail.ReadMessage(bytes.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	boundary := params["boundary"]
	encoded := base64.StdEncoding.EncodeToString([]byte(variables))
	replace := func(old, new string) []byte { return bytes.Replace(valid, []byte(old), []byte(new), 1) }
	extraPart := "\r\n--" + boundary + "\r\nContent-Type: text/plain\r\n\r\nextra\r\n--" + boundary + "--"
	nestedAttachment := bytes.Replace(valid, []byte("\r\n\r\n"), []byte("\r\nContent-Disposition: attachment; filename=variables.eml\r\n\r\n"), 1)
	innerWithAttachment := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=mixed\r\n\r\n--mixed\r\n" + string(nestedAttachment) + "\r\n--mixed--\r\n"
	cases := map[string][]byte{
		"malformed boundary parameter":   replace("multipart/mailgun-variables; boundary=", "multipart/mailgun-variables; broken; boundary="),
		"conflicting root types":         replace("From: outer@example.test\r\n", "From: outer@example.test\r\nContent-Type: text/plain\r\n"),
		"unsupported container alias":    replace("multipart/mailgun-variables", "multipart/mailgun-recipient-variables"),
		"outer variable header":          replace("From: outer@example.test\r\n", "From: outer@example.test\r\nX-Mailgun-Recipient-Variables: {}\r\n"),
		"invalid base64":                 replace(encoded, "!!!!"),
		"incorrect encoding":             replace("Content-Transfer-Encoding: base64", "Content-Transfer-Encoding: quoted-printable"),
		"incorrect inner part":           replace("Content-Type: message/rfc822", "Content-Type: text/plain"),
		"extra part":                     replace("\r\n--"+boundary+"--", extraPart),
		"truncated boundary":             bytes.TrimSuffix(valid, []byte("--\r\n")),
		"invalid JSON":                   variableContainer(t, "{bad}", inner),
		"unknown recipient":              variableContainer(t, `{"other@example.test":{"name":"Other"}}`, inner),
		"nested container":               variableContainer(t, variables, string(valid)),
		"nested container as attachment": variableContainer(t, variables, innerWithAttachment),
		"oversized variables":            variableContainer(t, `{"alice@example.test":{"name":"`+strings.Repeat("x", 1<<20)+`"}}`, inner),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			h := newTemplateHarness(t, "open")
			fields := []testField{textField("to", "alice@example.test"), {name: "message", filename: "message.eml", data: raw}}
			w := requestPersonalizedMIME(t, h, fields, h.env, "")
			if w.Code != http.StatusBadRequest {
				t.Fatalf("invalid container returned %d: %s", w.Code, w.Body.String())
			}
			if len(h.captures()) != 0 {
				t.Fatal("invalid container created a capture")
			}
		})
	}
}

func TestMIMERecipientVariableContainerCapture(t *testing.T) {
	h := newTemplateHarness(t, "open")
	inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n" +
		"X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Header\",\"city\":\"Riyadh\"},\"bob@example.test\":{\"name\":\"Header\",\"city\":\"Jeddah\"}}\r\n" +
		"X-Mailgun-Variables: {\"name\":\"%recipient.name%\"}\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=inner\r\n\r\n" +
		"--inner\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.name% from %recipient.city%; group %recipient.group%\r\n" +
		"--inner\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=fixture.bin\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString([]byte("binary %recipient.name% \x00\xff")) + "\r\n--inner--\r\n"
	variables := `{"alice@example.test":{"name":"Alice","private":"alice-unused"},"bob@example.test":{"name":"Bob","private":"bob-unused"}}`
	raw := variableContainer(t, variables, inner)
	fields := []testField{
		textField("to", "alice@example.test, bob@example.test"),
		{name: "message", filename: "message.eml", contentType: "message/rfc822", data: raw},
		textField("recipient-variables", `{"alice@example.test":{"name":"API","group":"one"},"bob@example.test":{"name":"API","group":"two"}}`),
	}
	w := requestPersonalizedMIME(t, h, fields, h.env, "")
	if w.Code != http.StatusOK {
		t.Fatalf("container returned %d: %s", w.Code, w.Body.String())
	}
	items := h.captures()
	if len(items) != 2 {
		t.Fatalf("got %d captures, want two", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
			t.Fatalf("read capture: %v", err)
		}
		name, city, group, other := "Alice", "Riyadh", "one", "bob@example.test"
		if message.To[0].Address == "bob@example.test" {
			name, city, group, other = "Bob", "Jeddah", "two", "alice@example.test"
		}
		if message.Subject != "Hello "+name || !strings.Contains(message.Text, "Hello "+name+" from "+city+"; group "+group) {
			t.Fatalf("incorrect variable precedence for %s", name)
		}
		part, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
		if err != nil || !bytes.Equal(part.Content, []byte("binary %recipient.name% \x00\xff")) || message.CaptureMetadata["name"] != name {
			t.Fatal("attachment or personalized metadata changed")
		}
		stored, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(stored, []byte(other)) || bytes.Contains(stored, []byte("unused")) || bytes.Contains(bytes.ToLower(stored), []byte("x-mailgun-recipient-variables")) || bytes.Contains(stored, []byte(base64.StdEncoding.EncodeToString([]byte(variables)))) || !bytes.Contains(stored, []byte("Received: from transport.example.test")) {
			t.Fatal("capture leaked container data or lost the transport trace")
		}
	}
}

func TestMIMERecipientVariableContainerFoldedBase64(t *testing.T) {
	h := newTemplateHarness(t, "open")
	inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.name%\r\n"
	variables := `{"alice@example.test":{"name":"Alice"}}`
	raw := variableContainer(t, variables, inner)
	encoded := base64.StdEncoding.EncodeToString([]byte(variables))
	folded := encoded[:12] + " \t\r\n" + encoded[12:]
	raw = bytes.Replace(raw, []byte(encoded), []byte(folded), 1)
	fields := []testField{textField("to", "alice@example.test"), {name: "message", filename: "message.eml", data: raw}}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK || len(h.captures()) != 1 {
		t.Fatalf("folded base64 container returned %d", w.Code)
	}
}

func TestMIMERecipientVariableContainerScopedSchedule(t *testing.T) {
	h := newTemplateHarness(t, "local")
	inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.name%\r\n"
	raw := variableContainer(t, `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`, inner)
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	fields := []testField{textField("to", "alice@example.test, bob@example.test"), {name: "message", filename: "message.eml", data: raw}, textField("o:deliverytime", due.Format(time.RFC1123Z))}
	if w := requestPersonalizedMIME(t, h, fields, h.env, h.viewer); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer submitted scheduled batch: %d", w.Code)
	}
	// In local-account mode the credential chooses the environment; the open
	// workspace selector header must not override that scope.
	w := requestPersonalizedMIME(t, h, fields, h.other, h.writer)
	items, err := storage.ListScheduledEmails(context.Background(), h.env)
	if w.Code != http.StatusOK || err != nil || len(items) != 1 || items[0].ID != w.Header().Get("X-MIM-DevLab-Scheduled-ID") || items[0].Count != 2 || !items[0].Due.Equal(due) || len(h.captures()) != 0 {
		t.Fatalf("scoped schedule failed: status %d, %v", w.Code, err)
	}
	other, err := storage.ListScheduledEmails(context.Background(), h.other)
	if err != nil || len(other) != 0 {
		t.Fatal("scheduled batch crossed environments")
	}
	if err := storage.CancelScheduledEmail(h.actor, h.env, items[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestMIMERecipientVariableContainerFailureRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n\r\nHello %recipient.name%\r\n"
			raw := variableContainer(t, `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`, inner)
			fields := []testField{textField("to", "alice@example.test, bob@example.test"), {name: "message", filename: "message.eml", data: raw}}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_container_http BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("storage failure returned %d", w.Code)
			}
			want := 0
			if mode == "standalone" {
				want = 1 // The existing standalone API stores immediate recipients separately.
			}
			if len(batchCaptures(t, h)) != want {
				t.Fatal("unexpected batch rollback outcome")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_container_http`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_container_http AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, h.token.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusUnauthorized || len(batchCaptures(t, h)) != 0 {
					t.Fatal("credential revocation did not roll back the batch")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_container_http`); err != nil {
					t.Fatal(err)
				}
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK || len(batchCaptures(t, h)) != want+2 {
				t.Fatal("capture did not recover after storage failure")
			}
		})
	}
}
