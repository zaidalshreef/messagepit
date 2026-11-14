package smtpd

import (
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPGreetingRequiresArgumentAndPreservesEnvelope(t *testing.T) {
	for _, verb := range []string{"HELO", "EHLO"} {
		t.Run(verb, func(t *testing.T) {
			observed := make(chan observedEnvelope, 1)
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
				observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
				return nil
			}}
			c := newSizeSMTPClient(t, server)
			c.command("MAIL FROM:<original@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command(verb+"   ", 501)
			sendEnvelopeTestData(t, c, "Synthetic")
			got := <-observed
			if got.from != "original@example.test" || len(got.to) != 1 || got.to[0] != "recipient@example.test" || !strings.Contains(got.data, "Received: from client.example.test ") {
				t.Fatal("rejected greeting changed the accepted envelope or client identity")
			}
			c.command("MAIL FROM:<discarded@example.test>", 250)
			c.command("RCPT TO:<discarded@example.test>", 250)
			// RFC 5321 advises tolerating historical identifying text after a literal.
			c.command(strings.ToLower(verb)+" [127.0.0.1] legacy-client", 250)
			c.command("DATA", 503)
			c.command("MAIL FROM:<new@example.test>", 250)
			c.command("RCPT TO:<new@example.test>", 250)
			sendEnvelopeTestData(t, c, "Synthetic")
			got = <-observed
			if got.from != "new@example.test" || len(got.to) != 1 || got.to[0] != "new@example.test" || !strings.Contains(got.data, "Received: from [127.0.0.1] legacy-client ") {
				t.Fatal("accepted greeting did not reset the old transaction or retain its identity")
			}
			c.command("QUIT", 221)
		})
	}
}

func TestSMTPGreetingMissingBeforeInitialization(t *testing.T) {
	client, _, _ := startTLSServer(t, &Server{})
	smtpReply(t, client, "HELO", 501)
	smtpReply(t, client, "EHLO  ", 501)
	smtpReply(t, client, "MAIL FROM:<sender@example.test>", 503)
	smtpReply(t, client, "eHlO [IPv6:2001:db8::1]", 250)
	smtpReply(t, client, "MAIL FROM:<sender@example.test>", 250)
	smtpReply(t, client, "QUIT", 221)
}

func TestSMTPGreetingFailureCaptureModes(t *testing.T) {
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
			if mode == "local" {
				token, secret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "SMTP greeting", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
				c := newSizeSMTPClient(t, server)
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + token.ID + "\x00" + secret))
				c.command("AUTH PLAIN "+encoded, 235)
				verifyGreetingCapture(t, c, fixture, mode)
			} else {
				verifyGreetingCapture(t, newSizeSMTPClient(t, server), fixture, mode)
			}
		})
	}
}

func verifyGreetingCapture(t *testing.T, c *sizeSMTPClient, fixture smtpScheduleFixture, mode string) {
	t.Helper()
	c.command("MAIL FROM:<sender@example.test>", 250)
	c.command("RCPT TO:<recipient@example.test>", 250)
	c.command("HELO", 501)
	c.command("EHLO", 501)
	sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Greeting recovery\r\n\r\nSynthetic")
	c.command("QUIT", 221)
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 1 || fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
		t.Fatal("rejected greeting caused an incorrect or cross-environment capture")
	}
	message, err := storage.ReadMessage(items[0].ID)
	wantUser := ""
	if mode == "local" {
		wantUser = "smtp"
	}
	if err != nil || message.ReturnPath != "sender@example.test" || len(message.To) != 1 || message.To[0].Address != "recipient@example.test" || message.Username != wantUser {
		t.Fatal("rejected greeting changed the accepted capture or authentication")
	}
}
