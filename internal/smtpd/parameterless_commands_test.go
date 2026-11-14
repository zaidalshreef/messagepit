package smtpd

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPParameterlessCommandsPreserveEnvelope(t *testing.T) {
	for _, command := range []string{"DATA unexpected", "RSET unexpected", "QUIT unexpected"} {
		t.Run(command, func(t *testing.T) {
			observed := make(chan observedEnvelope, 1)
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
				observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
				return nil
			}}
			c := newSizeSMTPClient(t, server)
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT TO:<first@example.test>", 250)
			c.command(command, 501)
			c.command("NOOP a-valid-argument", 250)
			c.command("RCPT TO:<second@example.test>", 250)
			c.command("dAtA \t ", 354)
			writer := c.conn.DotWriter()
			if _, err := io.WriteString(writer, "Synthetic\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.conn.ReadResponse(250); err != nil {
				t.Fatalf("valid DATA after rejected command failed: %v", err)
			}
			got := <-observed
			if got.from != "sender@example.test" || len(got.to) != 2 || got.to[0] != "first@example.test" || got.to[1] != "second@example.test" {
				t.Fatal("rejected command changed the accepted envelope")
			}
			c.command("MAIL FROM:<another@example.test>", 250)
			c.command("RCPT TO:<first@example.test>", 250)
			c.command("RSET \t ", 250)
			c.command("DATA", 503)
			c.command("QUIT \t ", 221)
		})
	}
}

func TestSMTPParameterlessCommandsCaptureModes(t *testing.T) {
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
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			c := newSizeSMTPClient(t, server)
			if mode == "local" {
				c.command("DATA invalid", 530)
				token, secret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "parameter SMTP", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + token.ID + "\x00" + secret))
				c.command("AUTH PLAIN "+encoded, 235)
			}
			c.command("DATA invalid", 503)
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			for _, command := range []string{"DATA invalid", "RSET invalid", "QUIT invalid"} {
				c.command(command, 501)
			}
			sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Syntax recovery\r\n\r\nSynthetic")
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.ReturnPath != "sender@example.test" || message.Subject != "Syntax recovery" {
				t.Fatal("capture lost the accepted sender")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
		})
	}
}

func TestSMTPParameterlessCommandsNoAutomaticDelivery(t *testing.T) {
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
	c.command("RCPT TO:<recipient@example.test>", 250)
	for _, command := range []string{"DATA invalid", "RSET invalid", "QUIT invalid"} {
		c.command(command, 501)
	}
	noSMTPConnections(t, relay, forward)
	if storage.CountTotal() != 0 {
		t.Fatal("invalid commands created a capture")
	}
	sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\n\r\nSynthetic")
	expectSMTPConnection(t, relay)
	expectSMTPConnection(t, forward)
	c.command("QUIT", 221)
}

func TestSMTPParameterlessCommandsTLSPrecedence(t *testing.T) {
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, TLSConfig: &tls.Config{}, TLSRequired: true}
	c := newSizeSMTPClient(t, server)
	c.command("DATA invalid", 530)
	c.command("RSET invalid", 530)
	c.command("QUIT invalid", 501)
	c.command("QUIT", 221)
}
