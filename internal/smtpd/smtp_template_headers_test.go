package smtpd

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/smtp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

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

func TestSMTPTemplateHeadersRejectConflictingExpansion(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>Hello</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	header := "X-Mailgun-Template-Name: welcome\r\n" + smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "two@example.test"}})
	_, err = saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"one@example.test", "two@example.test"}, templateSMTPMessage(header), nil, fixture.environment, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "550 ") || len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("conflicting template and SMTP API expansion was accepted")
	}
}

func templateSMTPMessage(headers string) []byte {
	return []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n" + headers +
		"Content-Type: text/html; charset=utf-8\r\n\r\n<p>Original</p>")
}

func TestSMTPTemplateHeadersLocalSession(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	_, err := storage.CreateEmailTemplate(smtpAPIActor(fixture), fixture.environment, storage.EmailTemplate{
		Name: "Welcome", Reference: "welcome", Subject: "Unused", HTML: "<p>Hello {{name}}</p>",
	})
	if err != nil {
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
	if err := send("X-Mailgun-Template-Name: missing\r\n"); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("invalid template returned %v", err)
	}
	if err := send("X-Mailgun-Template-Name: welcome\r\nX-Mailgun-Template-Variables: {\"name\":\"<Ali>\"}\r\n"); err != nil {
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
	if err := client.Quit(); err != nil {
		t.Fatal(err)
	}
}
