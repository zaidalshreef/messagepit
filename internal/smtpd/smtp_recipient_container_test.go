package smtpd

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func smtpVariableContainer(extraHeaders string) []byte {
	variables := `{"alice@example.test":{"name":"Alice","private":"alice-unused"},"bob@example.test":{"name":"Bob","private":"bob-unused"}}`
	inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n" +
		"X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Header\"},\"bob@example.test\":{\"name\":\"Header\"}}\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.name%\r\n"
	return smtpVariableContainerWithMessage(extraHeaders, variables, inner)
}

func smtpVariableContainerWithMessage(extraHeaders, variables, inner string) []byte {
	return []byte("Received: from transport.example.test by local.example.test\r\n" +
		"From: outer@example.test\r\n" + extraHeaders +
		"Content-Type: multipart/mailgun-variables; boundary=wrapper\r\n\r\n" +
		"--wrapper\r\nContent-Type: application/json\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString([]byte(variables)) +
		"\r\n--wrapper\r\nContent-Type: message/rfc822\r\n\r\n" +
		inner + "\r\n--wrapper--\r\n")
}

func TestSMTPRecipientVariableContainerSchedulingAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			envelope := []string{"alice@example.test", "bob@example.test"}
			send := func(headers string) (string, error) {
				return saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, smtpVariableContainer(headers), nil, fixture.environment, fixture.token)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_container BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := send(""); err == nil || len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("second capture failure did not roll back the batch")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_container`); err != nil {
				t.Fatal(err)
			}
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			header := "X-Mailgun-Deliver-By: " + due.Format(time.RFC1123Z) + "\r\n"
			id, err := send(header)
			if err != nil || id == "" || len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatalf("scheduled capture failed: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
			if err != nil || len(queued) != 1 || queued[0].ID != id || queued[0].Count != 2 || !queued[0].Due.Equal(due) {
				t.Fatal("scheduled recipients did not share one pending batch")
			}
			if fixture.other != "" {
				other, err := storage.ListScheduledEmails(context.Background(), fixture.other)
				if err != nil || len(other) != 0 {
					t.Fatal("scheduled batch crossed environments")
				}
			}
			if err := storage.CancelScheduledEmail(smtpAPIActor(fixture), fixture.environment, id); err != nil {
				t.Fatal(err)
			}
			if _, err := send(""); err != nil || len(smtpAPIMessages(t, fixture.environment)) != 2 {
				t.Fatalf("capture did not recover after storage failure: %v", err)
			}
		})
	}
}

func TestSMTPRecipientVariableContainerRejectsConflicts(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	envelope := []string{"alice@example.test", "bob@example.test"}
	for name, raw := range map[string][]byte{
		"mixed routing":         smtpVariableContainer("X-SMTPAPI: {\"to\":[\"alice@example.test\"]}\r\n"),
		"outer variable header": smtpVariableContainer("X-Mailgun-Recipient-Variables: {}\r\n"),
		"bad type":              bytes.Replace(smtpVariableContainer(""), []byte("multipart/mailgun-variables; boundary="), []byte("multipart/mailgun-variables; broken; boundary="), 1),
		"unsupported alias":     bytes.Replace(smtpVariableContainer(""), []byte("multipart/mailgun-variables"), []byte("multipart/mailgun-recipient-variables"), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, raw, nil, fixture.environment, fixture.token); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("invalid SMTP container returned %v", err)
			}
			if len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("invalid container created a capture")
			}
		})
	}
	if got := smtpTraceRecipients([]string{"private@example.test"}, smtpVariableContainer("")); len(got) != 0 {
		t.Fatal("SMTP trace contains the original envelope recipient")
	}
}

func TestSMTPRecipientVariableContainerCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			id, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"alice@example.test", "bob@example.test"}, smtpVariableContainer(""), nil, fixture.environment, fixture.token)
			if err != nil || id == "" {
				t.Fatalf("container capture failed: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("got %d captures, want two", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatalf("read capture: %v", err)
				}
				name, other := "Alice", "bob@example.test"
				if message.To[0].Address == "bob@example.test" {
					name, other = "Bob", "alice@example.test"
				}
				if message.Subject != "Hello "+name || !strings.Contains(message.Text, "Hello "+name) {
					t.Fatal("container variables did not take precedence")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("unused")) || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-recipient-variables")) || bytes.Contains(raw, []byte("multipart/mailgun-variables")) || !bytes.Contains(raw, []byte("Received: from transport.example.test")) {
					t.Fatal("capture leaked container data or lost the transport trace")
				}
			}
		})
	}
}
