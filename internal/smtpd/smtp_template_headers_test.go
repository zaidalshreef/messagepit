package smtpd

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"modernc.org/sqlite"
)

var smtpTemplateRevisionFunction atomic.Uint64

func TestSMTPTemplateVersionWithRecipients(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	input := storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "First {{name}} -id-", HTML: "<p>First {{name}} -id-</p>"}
	item, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Text, input.HTML = "Second {{name}}", "<p>Second {{name}}</p>"
	if _, err := storage.UpdateEmailTemplate(smtpAPIActor(fixture), fixture.environment, item.ID, item.Revision, input); err != nil {
		t.Fatal(err)
	}
	header := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"-name-\"}\r\n" +
		smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}, "-id-": {"1", "2"}}})
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
		t.Fatalf("versioned SMTP batch: %v", err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !strings.Contains(message.Text, "First ") || strings.Contains(message.Text, "Second ") {
			t.Fatal("SMTP batch did not use selected version")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-template-version")) {
			t.Fatal("SMTP version header was stored")
		}
	}
}

func TestSMTPTemplateHeadersWithRecipientVariables(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
				Name: "Welcome", Reference: "welcome-v1", Subject: "Unused subject", Text: "Dear {{name}} id %recipient.id%", HTML: "<p>Dear {{name}} id %recipient.id%</p>",
			})
			if err != nil {
				t.Fatal(err)
			}
			recipientHeaders := strings.Replace(smtpRecipientVariablesHeader(), "\"Alice\"", "\"<Alice & team>\"", 1)
			recipientHeaders = strings.Replace(recipientHeaders, "\"id\":101", "\"id\":\"{{unused}}\"", 1)
			header := "X-Mailgun-Template-Name: welcome-v1\r\n" +
				"X-Mailgun-Template-Variables: {\"name\":\"%recipient.name%\",\"unused\":\"private-template-only\"}\r\n" +
				recipientHeaders
			id, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"})
			if err != nil || id == "" {
				t.Fatalf("SMTP template capture failed: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("got %d captures", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
					t.Fatalf("capture or attachment missing: %v", err)
				}
				name, escaped, id, other := "<Alice & team>", "&lt;Alice &amp; team&gt;", "{{unused}}", "badr@example.test"
				if message.To[0].Address == "badr@example.test" {
					name, escaped, id, other = "بدر", "بدر", "202", "alice@example.test"
				}
				if !strings.Contains(message.Text, "Dear "+name+" id "+id) || !strings.Contains(message.HTML, "Dear "+escaped+" id "+id) || message.Subject != "مرحبا "+name {
					t.Fatal("SMTP template and recipient data were not rendered")
				}
				part, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
				if err != nil || !bytes.Equal(part.Content, []byte("attachment %recipient.name% \x00\xff")) {
					t.Fatal("template processing modified the attachment")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("private-template-only")) || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-template-variables")) {
					t.Fatal("template or recipient data leaked into another capture")
				}
			}
			if other := smtpAPIMessages(t, fixture.other); len(other) != 0 {
				t.Fatal("SMTP template capture crossed environments")
			}
		})
	}
}

func TestSMTPTemplateHeadersRequireWorkspaceAndExistingTemplate(t *testing.T) {
	for _, mode := range []string{"standalone", "open"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			data := templateSMTPMessage("X-Mailgun-Template-Name: missing\r\n")
			_, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"one@example.test"}, data, nil, fixture.environment, fixture.token)
			if err == nil || !strings.HasPrefix(err.Error(), "550 ") || len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatalf("unavailable template returned %v or stored a capture", err)
			}
		})
	}
}

func TestSMTPTemplateHeadersWithSMTPAPIExpansion(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
				Name: "Welcome", Reference: "welcome", Subject: "Unused", Text: "Dear {{name}} from {{details.city}} / {{fallback.source}} {{large}} id -id- nested -nested-", HTML: "<p>Dear {{name}} from {{details.city}} / {{fallback.source}} {{large}} id -id- nested -nested-</p>",
			})
			if err != nil {
				t.Fatal(err)
			}
			header := "X-Mailgun-Template-Name: welcome\r\n" +
				"X-Mailgun-Variables: {\"name\":\"incorrect\",\"fallback\":{\"source\":\"-city-\"},\"large\":9007199254740993}\r\n" +
				"X-Mailgun-Template-Variables: {\"name\":\"-name-\",\"details\":{\"city\":\"-city-\"},\"secret\":\"private-template-only\"}\r\n" +
				smtpAPIHeader(t, map[string]any{
					"to":          []string{"alice@example.test", "badr@example.test"},
					"sub":         map[string][]string{"-name-": {`<Alice & "A">`, "بدر"}, "-city-": {"Riyadh", "Jeddah"}, "-id-": {"{{secret}}", "22"}, "-nested-": {"-name-", "done"}},
					"unique_args": map[string]string{"trace": "-id-"},
				})
			if id, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil || id == "" {
				t.Fatalf("template with SMTP API expansion failed: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("got %d captures", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
					t.Fatal("capture or attachment missing")
				}
				name, escaped, city, id, nested, other := `<Alice & "A">`, `&lt;Alice &amp; &#34;A&#34;&gt;`, "Riyadh", "{{secret}}", "-name-", "badr@example.test"
				if message.To[0].Address == "badr@example.test" {
					name, escaped, city, id, nested, other = "بدر", "بدر", "Jeddah", "22", "done", "alice@example.test"
				}
				if message.Subject != "مرحبا "+name || !strings.Contains(message.Text, "Dear "+name+" from "+city+" / "+city+" 9007199254740993 id "+id+" nested "+nested) || !strings.Contains(message.HTML, "Dear "+escaped+" from "+city+" / "+city+" 9007199254740993 id "+id+" nested "+nested) {
					t.Fatal("template values, escaping or one-pass replacement were incorrect")
				}
				if message.CaptureMetadataUnavailable || message.CaptureMetadata["name"] != "incorrect" || message.CaptureMetadata["fallback"] != `{"source":"-city-"}` || message.CaptureMetadata["trace"] != id {
					t.Fatal("existing application metadata or personalized event arguments changed")
				}
				attachment, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
				if err != nil || !bytes.Equal(attachment.Content, []byte("attachment -name- \x00\xff")) {
					t.Fatal("the attachment was altered")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("private-template-only")) || bytes.Contains(raw, []byte(`"sub"`)) || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-template-variables")) {
					t.Fatal("recipient or template-only data leaked")
				}
			}
			if len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("template batch crossed environments")
			}
		})
	}
}

func TestSMTPTemplateHeadersWithSMTPAPIScheduling(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	template, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", Text: "Hello {{name}}", HTML: "<p>Hello {{name}}</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	header := "X-Mailgun-Template-Name: welcome\r\n" +
		"X-Mailgun-Template-Variables: {\"name\":\"-name-\"}\r\n" +
		smtpAPIHeader(t, map[string]any{
			"to":           []string{"alice@example.test", "badr@example.test"},
			"sub":          map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}},
			"send_each_at": []int64{now.Add(-time.Minute).Unix(), now.Add(3 * time.Second).Unix()},
		})
	if id, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil || id == "" {
		t.Fatalf("mixed template schedule failed: %v", err)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
	if err != nil || len(queued) != 1 || queued[0].Count != 1 || len(smtpAPIMessages(t, fixture.environment)) != 1 {
		t.Fatal("mixed template batch did not produce one capture and one queued message")
	}
	template.HTML = "<p>Changed {{name}}</p>"
	if _, err := storage.UpdateEmailTemplate(smtpAPIActor(fixture), fixture.environment, template.ID, template.Revision, template); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(10 * time.Second)
	for len(smtpAPIMessages(t, fixture.environment)) < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatal("scheduled template capture did not reach the inbox")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("scheduled capture is unreadable")
		}
		name := "Alice"
		if message.To[0].Address == "badr@example.test" {
			name = "Badr"
		}
		if strings.Contains(message.HTML, "Changed") || !strings.Contains(message.HTML, "Hello "+name) {
			t.Fatal("scheduled capture did not retain its submitted template revision")
		}
	}
}

func TestSMTPTemplateHeadersWithSMTPAPIFailureAndRecovery(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>Hello {{name}} from {{city}}</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	header := func(secondCity string) string {
		return "X-Mailgun-Template-Name: welcome\r\n" +
			"X-Mailgun-Template-Variables: {\"name\":\"-name-\",\"city\":\"-city-\"}\r\n" +
			smtpAPIHeader(t, map[string]any{
				"to":  []string{"alice@example.test", "badr@example.test"},
				"sub": map[string][]string{"-name-": {"Alice", "Badr"}, "-city-": {"Riyadh", secondCity}, "-nested-": {"one", "two"}},
			})
	}
	envelope := []string{"placeholder@example.test"}
	for _, secondCity := range []string{"bad\r\nBcc: private@example.test", strings.Repeat("x", 4097)} {
		if _, err := smtpSubstitutionMessage(t, fixture, envelope, header(secondCity)); err == nil || !strings.HasPrefix(err.Error(), "550 ") || len(smtpAPIMessages(t, fixture.environment)) != 0 {
			t.Fatal("invalid second recipient stored a partial batch")
		}
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER fail_smtp_template_expansion BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := smtpSubstitutionMessage(t, fixture, envelope, header("Jeddah")); err == nil || len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("second-write failure did not roll back the batch")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_smtp_template_expansion`); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_smtp_template_expansion AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, fixture.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := smtpSubstitutionMessage(t, fixture, envelope, header("Jeddah")); !errors.Is(err, serviceauth.ErrUnauthorized) || len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatalf("in-flight revocation left captures or returned %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_smtp_template_expansion`); err != nil {
		t.Fatal(err)
	}
	if _, err := smtpSubstitutionMessage(t, fixture, envelope, header("Jeddah")); err != nil || len(smtpAPIMessages(t, fixture.environment)) != 2 {
		t.Fatalf("template batch did not recover: %v", err)
	}
}

func TestSMTPTemplateHeadersWithSMTPAPIUsesOneRevision(t *testing.T) {
	var reads atomic.Int32
	function := fmt.Sprintf("smtp_template_revision_%d", smtpTemplateRevisionFunction.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if reads.Add(1) == 1 {
			return args[0], nil
		}
		return "<p>Changed {{name}}</p>", nil
	}); err != nil {
		t.Fatal(err)
	}
	fixture := newSMTPScheduleFixture(t, "open")
	_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>Original {{name}}</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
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
	header := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Variables: {\"name\":\"-name-\"}\r\n" +
		smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}}})
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 || reads.Load() != 1 {
		t.Fatal("SMTP batch did not use one template revision")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !strings.Contains(message.HTML, "Original ") || strings.Contains(message.HTML, "Changed ") {
			t.Fatal("recipients received different template revisions")
		}
	}
}

func TestSMTPTemplateHeadersWithSMTPAPIOutputLimit(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Bounded", Reference: "bounded", Subject: "Unused", HTML: "<p>" + strings.Repeat("-blob-", 600) + "</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	header := func(value string) string {
		return "X-Mailgun-Template-Name: bounded\r\n" + smtpAPIHeader(t, map[string]any{
			"to":  []string{"one@example.test", "two@example.test"},
			"sub": map[string][]string{"-blob-": {value, value}},
		})
	}
	envelope := []string{"placeholder@example.test"}
	if _, err := smtpSubstitutionMessage(t, fixture, envelope, header(strings.Repeat("x", 2048))); err == nil || !strings.HasPrefix(err.Error(), "552 ") || len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatalf("oversized template output returned %v or stored data", err)
	}
	if _, err := smtpSubstitutionMessage(t, fixture, envelope, header(strings.Repeat("x", 100))); err != nil || len(smtpAPIMessages(t, fixture.environment)) != 2 {
		t.Fatalf("template output did not recover after limit failure: %v", err)
	}
}

func templateSMTPMessage(headers string) []byte {
	return []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n" + headers +
		"Content-Type: text/html; charset=utf-8\r\n\r\n<p>Original</p>")
}

func TestSMTPTemplateHeadersLocalSession(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	template, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>Hello {{name}}</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UpdateEmailTemplate(smtpAPIActor(fixture), fixture.environment, template.ID, template.Revision, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>New {{name}}</p>",
	}); err != nil {
		t.Fatal(err)
	}
	token, secret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "SMTP client", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthHandler: authHandler,
		AuthMechs: map[string]bool{"PLAIN": true}, AuthRequired: true, MsgIDHandler: mailHandler}
	clientConn, serverConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.newSession(serverConn).serve()
	}()
	defer func() {
		clientConn.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("SMTP session did not stop")
		}
	}()
	client, err := smtp.NewClient(clientConn, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Auth(smtp.PlainAuth("", "mpt_"+token.ID, secret, "localhost")); err != nil {
		t.Fatal(err)
	}
	send := func(header string) error {
		if err := client.Mail("sender@example.test"); err != nil {
			return err
		}
		if err := client.Rcpt("one@example.test"); err != nil {
			return err
		}
		writer, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := io.WriteString(writer, string(templateSMTPMessage(header))); err != nil {
			return err
		}
		return writer.Close()
	}
	if err := send("X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 3\r\n"); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("invalid version returned %v", err)
	}
	if err := send("X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"<Ali>\"}\r\n"); err != nil {
		t.Fatalf("SMTP retry failed: %v", err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 1 {
		t.Fatalf("got %d captures", len(items))
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || !strings.Contains(message.HTML, "Hello &lt;Ali&gt;") {
		t.Fatal("SMTP session did not capture the rendered template")
	}
	batchHeader := "X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Version: 1\r\nX-Mailgun-Template-Variables: {\"name\":\"<Ali>\"}\r\n" +
		smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}})
	if err := send(batchHeader); err != nil {
		t.Fatalf("SMTP batch without substitutions failed: %v", err)
	}
	items = smtpAPIMessages(t, fixture.environment)
	if len(items) != 3 {
		t.Fatalf("SMTP session produced %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !strings.Contains(message.HTML, "Hello &lt;Ali&gt;") {
			t.Fatal("SMTP batch lost the rendered template")
		}
	}
	if err := client.Quit(); err != nil {
		t.Fatal(err)
	}
}
