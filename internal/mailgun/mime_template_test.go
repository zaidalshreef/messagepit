package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
	"modernc.org/sqlite"
)

var templateRevisionFunction atomic.Uint64

func templateMIMEMessage(headers string) []byte {
	return []byte("From: sender@example.test\r\nTo: one@example.test\r\nBcc: hidden@example.test\r\n" +
		"Subject: Literal subject\r\nMessage-ID: <mime-template@example.test>\r\n" + headers +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\nPreamble\r\n" +
		"--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n" +
		"--inner\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nOriginal text\r\n" +
		"--inner\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Original HTML</p>\r\n" +
		"--inner--\r\n--outer\r\nContent-Type: application/octet-stream; name=fixture.bin\r\n" +
		"Content-Disposition: attachment; filename=fixture.bin\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString([]byte("synthetic attachment\x00\xff")) + "\r\n--outer--\r\nEpilogue\r\n")
}

func TestMIMETemplateHeadersCapture(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			h.add(storage.EmailTemplate{Name: "Welcome", Reference: "welcome-v1", Subject: "Unused subject", Text: "Text {{name}} from {{city}}", HTML: "<p>{{name}} from {{city}}</p>"})
			headers := "X-Mailgun-Template-Name: welcome-v1\r\n" +
				"X-Mailgun-Variables: {\"name\":\"old\",\"city\":\"Riyadh\"}\r\n" +
				"X-Mailgun-Template-Variables: {\"name\":\"<علي>\",\"unused\":\"private-template-only\"}\r\n"
			fields := []testField{textField("to", "one@example.test"), {name: "message", data: templateMIMEMessage(headers)}, textField("v:campaign", "synthetic")}
			if mode == "local" {
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
				if w := requestPersonalizedMIME(t, h, fields, h.other, h.otherWriter); w.Code != http.StatusBadRequest {
					t.Fatalf("other environment returned %d", w.Code)
				}
			} else if w := requestPersonalizedMIME(t, h, fields, h.other, ""); w.Code != http.StatusBadRequest {
				t.Fatalf("other environment returned %d", w.Code)
			}
			w := requestPersonalizedMIME(t, h, fields, h.env, h.writer)
			if w.Code != http.StatusOK {
				t.Fatalf("MIME template returned %d: %s", w.Code, w.Body.String())
			}
			items := h.captures()
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Subject != "Literal subject" || !strings.Contains(message.Text, "Text <علي> from Riyadh") || !strings.Contains(message.HTML, "&lt;علي&gt; from Riyadh") || len(message.Bcc) != 1 || len(message.Attachments) != 1 || message.CaptureMetadata["campaign"] != "synthetic" {
				t.Fatalf("template MIME content or metadata mismatch: %v", err)
			}
			attachment, err := storage.GetAttachmentPart(items[0].ID, message.Attachments[0].PartID)
			if err != nil || !bytes.Equal(attachment.Content, []byte("synthetic attachment\x00\xff")) {
				t.Fatal("template rendering modified the attachment")
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || bytes.Contains(raw, []byte("private-template-only")) || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-template-variables")) || bytes.Contains(bytes.ToLower(raw), []byte("bcc:")) || !bytes.Contains(raw, []byte("Preamble")) || !bytes.Contains(raw, []byte("Epilogue")) {
				t.Fatal("template-only variables or Bcc leaked, or MIME structure changed")
			}
		})
	}
}

func TestMIMETemplateHeadersRejectInvalidAndRecover(t *testing.T) {
	h := newTemplateHarness(t, "open")
	h.add(storage.EmailTemplate{Name: "Welcome", Reference: "welcome-v1", Subject: "Welcome", HTML: "<p>Hello {{name}}</p>"})
	for name, headers := range map[string]string{
		"missing template":    "X-Mailgun-Template-Name: missing\r\n",
		"duplicate template":  "X-Mailgun-Template-Name: welcome-v1\r\nX-Mailgun-Template-Name: welcome-v1\r\n",
		"invalid variables":   "X-Mailgun-Template-Name: welcome-v1\r\nX-Mailgun-Template-Variables: {bad}\r\n",
		"duplicate JSON":      "X-Mailgun-Template-Name: welcome-v1\r\nX-Mailgun-Template-Variables: {\"x\":1,\"x\":2}\r\n",
		"duplicate variables": "X-Mailgun-Template-Name: welcome-v1\r\nX-Mailgun-Template-Variables: {}\r\nX-Mailgun-Template-Variables: {}\r\n",
		"unsupported version": "X-Mailgun-Template-Name: welcome-v1\r\nX-Mailgun-Template-Version: previous\r\n",
		"variables alone":     "X-Mailgun-Template-Variables: {}\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			fields := []testField{textField("to", "one@example.test"), {name: "message", data: templateMIMEMessage(headers)}}
			if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusBadRequest || len(h.captures()) != 0 {
				t.Fatalf("invalid template returned %d or stored a capture", w.Code)
			}
		})
	}
	plain := []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Plain\r\nX-Mailgun-Template-Name: welcome-v1\r\nContent-Type: text/plain\r\n\r\nOriginal")
	if w := requestPersonalizedMIME(t, h, []testField{textField("to", "one@example.test"), {name: "message", data: plain}}, h.env, ""); w.Code != http.StatusBadRequest || len(h.captures()) != 0 {
		t.Fatal("a MIME message without an HTML part was accepted")
	}
	fields := []testField{textField("to", "one@example.test"), {name: "message", data: templateMIMEMessage("X-Mailgun-Template-Name: welcome-v1\r\nX-Mailgun-Template-Variables: {\"name\":\"Ali\"}\r\n")}}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK || len(h.captures()) != 1 {
		t.Fatalf("valid retry returned %d", w.Code)
	}
}

func TestMIMETemplatePersonalizedBatchAndRecovery(t *testing.T) {
	h := newTemplateHarness(t, "local")
	h.add(storage.EmailTemplate{Name: "Personal", Reference: "personal", Subject: "Unused", Text: "Dear {{name}} id %recipient.id%", HTML: "<p>Dear {{name}} id %recipient.id%</p>"})
	headers := "X-Mailgun-Template-Name: personal\r\nX-Mailgun-Template-Variables: {\"name\":\"%recipient.name%\",\"secret\":\"private-template-only\"}\r\n"
	fields := []testField{
		textField("to", "alice@example.test, bob@example.test"), {name: "message", data: templateMIMEMessage(headers)},
		textField("recipient-variables", `{"alice@example.test":{"name":"<Alice \"A\">","id":"{{secret}}"},"bob@example.test":{"name":"Bob","id":2}}`),
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_template_mime BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusInternalServerError || len(h.captures()) != 0 {
		t.Fatal("storage failure did not roll back the personalized batch")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_template_mime`); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_template_mime AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, h.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusUnauthorized || len(h.captures()) != 0 {
		t.Fatal("in-flight revocation did not roll back the batch")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_template_mime`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE email_templates SET Subject='' WHERE EnvironmentID=? AND Reference='personal'`, h.env); err != nil {
		t.Fatal(err)
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusInternalServerError || len(h.captures()) != 0 {
		t.Fatal("unreadable template did not fail safely")
	}
	if _, err := db.Exec(`UPDATE email_templates SET Subject='Unused' WHERE EnvironmentID=? AND Reference='personal'`, h.env); err != nil {
		t.Fatal(err)
	}
	if w := requestPersonalizedMIME(t, h, fields, h.other, h.writer); w.Code != http.StatusOK {
		t.Fatalf("personalized retry returned %d", w.Code)
	}
	items := h.captures()
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
			t.Fatal("personalized template capture or attachment is missing")
		}
		name, escaped, id, other := `<Alice "A">`, `&lt;Alice &#34;A&#34;&gt;`, "{{secret}}", "bob@example.test"
		if message.To[0].Address == "bob@example.test" {
			name, escaped, id, other = "Bob", "Bob", "2", "alice@example.test"
		}
		if !strings.Contains(message.Text, "Dear "+name+" id "+id) || !strings.Contains(message.HTML, "Dear "+escaped+" id "+id) {
			t.Fatal("template model or literal recipient value rendered incorrectly")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("private-template-only")) || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-template-variables")) {
			t.Fatal("personalized capture leaked private variables or another recipient")
		}
	}
	if other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10); err != nil || len(other) != 0 {
		t.Fatal("personalized template capture crossed environments")
	}
}

func TestMIMETemplateScheduledCapture(t *testing.T) {
	h := newTemplateHarness(t, "local")
	h.add(storage.EmailTemplate{Name: "Scheduled", Reference: "scheduled", Subject: "Unused", HTML: "<p>Hello {{name}}</p>"})
	headers := "X-Mailgun-Template-Name: scheduled\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"Ali\"}\r\n"
	due := time.Now().Add(3 * time.Second).UTC().Truncate(time.Second)
	fields := []testField{textField("to", "one@example.test"), {name: "message", data: templateMIMEMessage(headers)}, textField("o:deliverytime", due.Format(time.RFC1123Z))}
	w := requestPersonalizedMIME(t, h, fields, h.env, h.writer)
	queued, err := storage.ListScheduledEmails(context.Background(), h.env)
	if w.Code != http.StatusOK || err != nil || len(queued) != 1 || queued[0].ID != w.Header().Get("X-MIM-DevLab-Scheduled-ID") || !queued[0].Due.Equal(due) || len(h.captures()) != 0 {
		t.Fatal("template message did not enter the existing scoped queue")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE email_templates SET HTMLBody='<p>Changed</p>' WHERE EnvironmentID=? AND Reference='scheduled'`, h.env); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(10 * time.Second)
	for len(h.captures()) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	items := h.captures()
	if len(items) != 1 {
		t.Fatal("scheduled template did not reach the inbox")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || !strings.Contains(message.HTML, "Hello Ali") || strings.Contains(message.HTML, "Changed") {
		t.Fatal("scheduled capture did not preserve the submitted template result")
	}
}

func TestMIMETemplateBatchRejectsDifferentNames(t *testing.T) {
	h := newTemplateHarness(t, "open")
	for _, name := range []string{"first", "second"} {
		h.add(storage.EmailTemplate{Name: name, Reference: name, Subject: "Unused", HTML: "<p>" + name + "</p>"})
	}
	headers := "X-Mailgun-Template-Name: %recipient.template%\r\n"
	fields := []testField{textField("to", "alice@example.test, bob@example.test"), {name: "message", data: templateMIMEMessage(headers)}, textField("recipient-variables", `{"alice@example.test":{"template":"first"},"bob@example.test":{"template":"second"}}`)}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusBadRequest || len(h.captures()) != 0 {
		t.Fatal("a batch with different template names was accepted")
	}
}

func TestMIMETemplateValidationOnly(t *testing.T) {
	h := newTemplateHarness(t, "local")
	h.add(storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>Hello {{name}}</p>"})
	headers := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Variables: {\"name\":\"Ali\"}\r\n"
	fields := []testField{textField("to", "one@example.test"), {name: "message", data: templateMIMEMessage(headers)}}
	body, contentType := testMultipart(t, fields)
	r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages.mime", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	r.Header.Set(mailadapter.ValidationOnlyHeader, "true")
	r.SetBasicAuth("api", h.writer)
	w := httptest.NewRecorder()
	CreateMIMEMessage(w, r)
	queued, err := storage.ListScheduledEmails(context.Background(), h.env)
	if w.Code != http.StatusOK || w.Header().Get(mailadapter.ValidatedHeader) != "true" || err != nil || len(queued) != 0 || len(h.captures()) != 0 {
		t.Fatal("template validation created a capture or queue item")
	}
}

func TestMIMETemplateBatchUsesOneRevision(t *testing.T) {
	var reads atomic.Int32
	function := fmt.Sprintf("template_revision_%d", templateRevisionFunction.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if reads.Add(1) == 1 {
			return args[0], nil
		}
		return "<p>Changed {{name}}</p>", nil
	}); err != nil {
		t.Fatal(err)
	}
	h := newTemplateHarness(t, "open")
	h.add(storage.EmailTemplate{Name: "Revision", Reference: "revision", Subject: "Unused", HTML: "<p>Original {{name}}</p>"})
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`ALTER TABLE email_templates RENAME TO email_templates_backing`); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW email_templates AS SELECT ID, EnvironmentID, Name, Reference, Subject, TextBody, ` + function + `(HTMLBody) AS HTMLBody, Revision, Created, Updated, Kind, LayoutID FROM email_templates_backing`
	if _, err := db.Exec(view); err != nil {
		t.Fatal(err)
	}
	headers := "X-Mailgun-Template-Name: revision\r\nX-Mailgun-Template-Variables: {\"name\":\"%recipient.name%\"}\r\n"
	fields := []testField{textField("to", "alice@example.test, bob@example.test"), {name: "message", data: templateMIMEMessage(headers)}, textField("recipient-variables", `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`)}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("batch returned %d", w.Code)
	}
	items := h.captures()
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !strings.Contains(message.HTML, "Original ") || strings.Contains(message.HTML, "Changed ") {
			t.Fatal("a batch used more than one template revision")
		}
	}
	if reads.Load() != 1 {
		t.Fatalf("template was resolved %d times", reads.Load())
	}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK || reads.Load() != 2 {
		t.Fatal("a subsequent batch did not resolve the current template revision")
	}
	changed := 0
	for _, item := range h.captures() {
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(message.HTML, "Changed ") {
			changed++
		}
	}
	if changed != 2 {
		t.Fatalf("the next batch has %d captures with the new revision", changed)
	}
}
