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

func TestSMTPRecipientIdentityCapture(t *testing.T) {
	cases := []struct {
		name, headers string
		envelope      []string
		wantTo        []string
		wantCc        []string
		wantBcc       []string
	}{
		{
			name: "case distinct and quoted recipients",
			headers: "To: User@example.test, ÜserΣ@example.test, HeaderOnly@example.test\r\n" +
				"Cc: \"Visible@tag\"@example.test\r\nBcc: First@example.test\r\n",
			envelope: []string{"User@EXAMPLE.test", "user@example.test", "ÜserΣ@EXAMPLE.test", "üserσ@example.test", "\"Visible@tag\"@EXAMPLE.test", "First@EXAMPLE.test", "first@example.test", "\"Blind@tag\"@example.test"},
			wantTo:   []string{"User@example.test", "ÜserΣ@example.test", "HeaderOnly@example.test"},
			wantCc:   []string{"Visible@tag@example.test"},
			wantBcc:  []string{"First@example.test", "user@example.test", "üserσ@example.test", "first@example.test", "Blind@tag@example.test"},
		},
		{
			name:     "quoted visible address is not blind",
			headers:  "To: \"Only@tag\"@example.test\r\n",
			envelope: []string{"\"Only@tag\"@EXAMPLE.test"},
			wantTo:   []string{"Only@tag@example.test"},
		},
	}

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
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "recipient identity", access.Developer, time.Hour)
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
			seen := make(map[string]bool)
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					previousTest := c.t
					c.t = t
					defer func() { c.t = previousTest }()
					c.command("MAIL FROM:<sender@example.test>", 250)
					for _, recipient := range tc.envelope {
						c.command("RCPT TO:<"+recipient+">", 250)
					}
					sendEnvelopeTestData(t, c, "From: sender@example.test\r\n"+tc.headers+"Subject: Synthetic identity\r\n\r\nBody")
					items := smtpAPIMessages(t, fixture.environment)
					var id string
					for _, item := range items {
						if !seen[item.ID] {
							if id != "" {
								t.Fatal("SMTP transaction created multiple captures")
							}
							id = item.ID
						}
					}
					if id == "" {
						t.Fatal("SMTP transaction did not create a capture")
					}
					seen[id] = true
					raw, err := storage.GetMessageRaw(id)
					if err != nil {
						t.Fatal(err)
					}
					parsed, err := mail.ReadMessage(bytes.NewReader(raw))
					if err != nil {
						t.Fatal(err)
					}
					inspected, err := storage.ReadMessage(id)
					if err != nil {
						t.Fatal(err)
					}
					for _, field := range []struct {
						name      string
						inspected []*mail.Address
						want      []string
					}{{"To", inspected.To, tc.wantTo}, {"Cc", inspected.Cc, tc.wantCc}, {"Bcc", inspected.Bcc, tc.wantBcc}} {
						var header []*mail.Address
						if parsed.Header.Get(field.name) != "" {
							header, err = parsed.Header.AddressList(field.name)
							if err != nil {
								t.Fatalf("invalid %s header: %v", field.name, err)
							}
						}
						addresses := func(values []*mail.Address) []string {
							var out []string
							for _, value := range values {
								out = append(out, value.Address)
							}
							return out
						}
						if got := addresses(header); !slices.Equal(got, field.want) {
							t.Errorf("raw %s = %q; want %q", field.name, got, field.want)
						}
						if got := addresses(field.inspected); !slices.Equal(got, field.want) {
							t.Errorf("inspected %s = %q; want %q", field.name, got, field.want)
						}
					}
				})
			}
			c.command("QUIT", 221)
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
		})
	}
}
