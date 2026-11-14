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
	"github.com/coreydaley/messagepit/internal/storage"
)

func sendEnvelopeTestData(t *testing.T, c *sizeSMTPClient, body string) {
	t.Helper()
	c.command("DATA", 354)
	writer := c.conn.DotWriter()
	if _, err := io.WriteString(writer, body+"\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.conn.ReadResponse(250); err != nil {
		t.Fatalf("SMTP DATA failed: %v", err)
	}
}

func TestSMTPEnvelopeKeywordsAtStart(t *testing.T) {
	observed := make(chan observedEnvelope, 2)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 1000, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
		observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
		return nil
	}}
	c := newSizeSMTPClient(t, server)
	for _, command := range []string{
		"MAIL XFROM:<sender@example.test>",
		"MAIL garbage FROM:<sender@example.test>",
		"MAIL notFROM:<>",
	} {
		c.command(command, 501)
		c.command("RCPT TO:<recipient@example.test>", 503)
	}
	c.command("MAIL FROM:<old@example.test>", 250)
	c.command("MAIL XFROM:<bad@example.test>", 501)
	c.command("RCPT TO:<recipient@example.test>", 503)
	c.command("mAiL   FrOm: <sender@example.test> BODY=8BITMIME,SIZE=100", 250)
	for _, command := range []string{
		"RCPT XTO:<hidden@example.test>",
		"RCPT garbage TO:<hidden@example.test>",
		"RCPT notTO:<hidden@example.test>",
	} {
		c.command(command, 501)
		c.command("DATA", 503)
	}
	c.command("rCpT   tO: <recipient@example.test>", 250)
	c.command("RCPT XTO:<hidden@example.test>", 501)
	c.command("MAIL XFROM:<bad@example.test>", 503)
	sendEnvelopeTestData(t, c, "Synthetic")
	first := <-observed
	if first.from != "sender@example.test" || len(first.to) != 1 || first.to[0] != "recipient@example.test" || strings.Contains(first.data, "hidden@example.test") {
		t.Fatal("a rejected sender or recipient entered the accepted envelope")
	}
	c.command("MAIL FROM:<>", 250)
	c.command("RCPT TO:<recipient@example.test>", 250)
	sendEnvelopeTestData(t, c, "Synthetic")
	second := <-observed
	if second.from != "" || len(second.to) != 1 || second.to[0] != "recipient@example.test" {
		t.Fatal("null reverse path was not retained")
	}
	c.command("QUIT", 221)
}

func TestSMTPEnvelopeKeywordsCaptureModes(t *testing.T) {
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
			var username, secret string
			if mode == "local" {
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "envelope SMTP writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				username, secret = "mpt_"+token.ID, issued
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			c := newSizeSMTPClient(t, server)
			if mode == "local" {
				c.command("MAIL XFROM:<sender@example.test>", 530)
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + secret))
				c.command("AUTH PLAIN "+encoded, 235)
			}
			c.command("MAIL XFROM:<sender@example.test>", 501)
			c.command("RCPT TO:<recipient@example.test>", 503)
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT XTO:<hidden@example.test>", 501)
			c.command("DATA", 503)
			c.command("RCPT TO:<recipient@example.test>", 250)
			sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Envelope syntax\r\n\r\nSynthetic")
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			raw, rawErr := storage.GetMessageRaw(items[0].ID)
			if err != nil || rawErr != nil || message.ReturnPath != "sender@example.test" || strings.Contains(string(raw), "hidden@example.test") {
				t.Fatal("rejected address entered the local capture")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
		})
	}
}

func TestSMTPEnvelopeRejectedRecipientDoesNotTriggerRelay(t *testing.T) {
	newSMTPScheduleFixture(t, "standalone")
	oldRelay := config.SMTPRelayConfig
	t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
	relayPort, relay := smtpConnectionObserver(t)
	forwardPort, forward := smtpConnectionObserver(t)
	config.SMTPRelayAll = true
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
	config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
	c := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler})
	c.command("MAIL FROM:<sender@example.test>", 250)
	c.command("RCPT XTO:<hidden@example.test>", 501)
	c.command("DATA", 503)
	noSMTPConnections(t, relay, forward)
	c.command("RCPT TO:<recipient@example.test>", 250)
	sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\n\r\nSynthetic")
	expectSMTPConnection(t, relay)
	expectSMTPConnection(t, forward)
	c.command("QUIT", 221)
}
