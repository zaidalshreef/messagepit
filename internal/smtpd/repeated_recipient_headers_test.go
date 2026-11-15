package smtpd

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/mail"
	"slices"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPRepeatedRecipientHeaders(t *testing.T) {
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
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "repeated recipients", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				username, secret = "mpt_"+token.ID, issued
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			c := newSizeSMTPClient(t, server)
			if mode == "local" {
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + secret))
				c.command("AUTH PLAIN "+encoded, 235)
			}
			c.command("MAIL FROM:<sender@example.test>", 250)
			for _, recipient := range []string{"first@example.test", "\"Quote@tag\"@example.test", "copy2@example.test", "blind2@example.test", "extra@example.test"} {
				c.command("RCPT TO:<"+recipient+">", 250)
			}
			sendEnvelopeTestData(t, c, "From: sender@example.test\r\n"+
				"To: first@example.test\r\nTo: \"Quote@tag\"@example.test\r\n"+
				"Cc: copy1@example.test\r\nCc: copy2@example.test\r\n"+
				"Bcc: blind1@example.test\r\nBcc: blind2@example.test\r\n"+
				"Subject: Repeated recipients\r\n\r\nSynthetic")
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := mail.ReadMessage(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			bcc := parsed.Header["Bcc"]
			if len(bcc) != 2 || bcc[0] != "blind1@example.test, extra@example.test" || bcc[1] != "blind2@example.test" {
				t.Errorf("raw Bcc fields = %q", bcc)
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, address := range message.Bcc {
				got = append(got, address.Address)
			}
			if want := []string{"blind1@example.test", "extra@example.test", "blind2@example.test"}; !slices.Equal(got, want) {
				t.Errorf("inspected Bcc = %q; want %q", got, want)
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
		})
	}
}
