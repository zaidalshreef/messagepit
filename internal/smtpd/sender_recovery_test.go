package smtpd

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/smtpd/chaos"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPRejectedReplacementSenderClearsEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		code          int
	}{
		{"missing address", "MAIL FROM:", 501},
		{"malformed address", "MAIL FROM:<invalid>", 553},
		{"oversized address", "MAIL FROM:<" + strings.Repeat("a", 1025) + "@example.test>", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := make(chan observedEnvelope, 1)
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
				observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
				return nil
			}}
			c := newSizeSMTPClient(t, server)
			c.command("MAIL FROM:<old@example.test>", 250)
			c.command(tc.command, tc.code)
			c.command("RCPT TO:<leak@example.test>", 503)
			c.command("DATA", 503)
			c.command("MAIL FROM:<new@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command("DATA", 354)
			writer := c.conn.DotWriter()
			if _, err := io.WriteString(writer, "Synthetic\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.conn.ReadResponse(250); err != nil {
				t.Fatalf("valid retry failed: %v", err)
			}
			got := <-observed
			if got.from != "new@example.test" || len(got.to) != 1 || got.to[0] != "recipient@example.test" {
				t.Fatal("rejected sender or recipient leaked into the new transaction")
			}
			c.command("QUIT", 221)
		})
	}
}

func TestSMTPRejectedReplacementSenderCaptureModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldEnvironment, oldPolicy := config.OpenCaptureEnvironment, config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() {
				config.OpenCaptureEnvironment, config.ScopedEmailCallbackPolicyFile = oldEnvironment, oldPolicy
			})
			config.ScopedEmailCallbackPolicyFile = ""
			if mode == "open" {
				config.OpenCaptureEnvironment = fixture.environment
			}
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler}
			var tokenID, username, secret string
			if mode == "local" {
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "sender recovery", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				tokenID, username, secret = token.ID, "mpt_"+token.ID, issued
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			c := newSizeSMTPClient(t, server)
			if mode == "local" {
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + secret))
				c.command("AUTH PLAIN "+encoded, 235)
			}
			c.command("MAIL FROM:<old@example.test>", 250)
			c.command("MAIL FROM:<invalid>", 553)
			c.command("RCPT TO:<leak@example.test>", 503)
			c.command("MAIL FROM:<new@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command("DATA", 354)
			writer := c.conn.DotWriter()
			if _, err := io.WriteString(writer, "From: new@example.test\r\nTo: recipient@example.test\r\nSubject: Sender recovery\r\n\r\nSynthetic\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.conn.ReadResponse(250); err != nil {
				t.Fatalf("retry was not captured: %v", err)
			}
			if mode == "local" {
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, tokenID); err != nil {
					t.Fatal(err)
				}
				c.command("MAIL FROM:<new@example.test>", 250)
				c.command("RCPT TO:<recipient@example.test>", 250)
				c.command("DATA", 354)
				writer := c.conn.DotWriter()
				if _, err := io.WriteString(writer, "From: new@example.test\r\nTo: recipient@example.test\r\n\r\nSynthetic\r\n"); err != nil {
					t.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				code, _, err := c.conn.ReadResponse(0)
				if err != nil || code < 400 || code > 599 {
					t.Fatal("revoked SMTP credential accepted another capture")
				}
			}
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures after recovery", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.ReturnPath != "new@example.test" || message.Subject != "Sender recovery" {
				t.Fatal("capture contains a stale sender")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
		})
	}
}

func TestSMTPRejectedSenderPreservesAcceptedRecipients(t *testing.T) {
	observed := make(chan observedEnvelope, 1)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
		observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
		return nil
	}}
	c := newSizeSMTPClient(t, server)
	c.command("MAIL FROM:<first@example.test>", 250)
	c.command("RCPT TO:<recipient@example.test>", 250)
	c.command("MAIL FROM:<invalid>", 503)
	c.command("DATA", 354)
	writer := c.conn.DotWriter()
	if _, err := io.WriteString(writer, "Synthetic\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.conn.ReadResponse(250); err != nil {
		t.Fatalf("original transaction was not retained: %v", err)
	}
	got := <-observed
	if got.from != "first@example.test" || len(got.to) != 1 || got.to[0] != "recipient@example.test" {
		t.Fatal("rejected command changed an active envelope")
	}
	c.command("QUIT", 221)
}

func TestSMTPTransientSenderFailureClearsEnvelope(t *testing.T) {
	oldEnabled, oldSender := chaos.Enabled, chaos.Config.Sender
	t.Cleanup(func() { chaos.Enabled, chaos.Config.Sender = oldEnabled, oldSender })
	chaos.Enabled = false
	server := &Server{Hostname: "localhost", DisableReverseDNS: true}
	c := newSizeSMTPClient(t, server)
	c.command("MAIL FROM:<old@example.test>", 250)
	chaos.Config.Sender = chaos.Trigger{ErrorCode: 451, Probability: 100}
	chaos.Enabled = true
	c.command("MAIL FROM:<new@example.test>", 451)
	c.command("RCPT TO:<leak@example.test>", 503)
	chaos.Enabled = false
	c.command("MAIL FROM:<new@example.test>", 250)
	c.command("RCPT TO:<recipient@example.test>", 250)
	c.command("RSET", 250)
	c.command("QUIT", 221)
}
