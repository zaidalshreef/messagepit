package smtpd

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPQuotedSpacesCapture(t *testing.T) {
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
			if mode != "standalone" {
				path := filepath.Join(t.TempDir(), "policy.json")
				policy := `{"targets":[{"environment_id":"` + fixture.environment + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
				if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
					t.Fatal(err)
				}
				config.ScopedEmailCallbackPolicyFile = path
			}
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler}
			var username, secret string
			if mode == "local" {
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "quoted SMTP mailbox", access.Developer, time.Hour)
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
			c.command("MAIL FROM:<bad sender@example.test>", 553)
			c.command(`MAIL FROM:<"bad" @example.test>`, 553)
			c.command(`MAIL FROM:<"bad sender"@example.test(comment)>`, 553)
			c.command(`MAIL FROM:<"broken>sender@example.test>`, 501)
			c.command(`MAIL FROM:<"From <Name>"@example.test>`, 250)
			c.command("RCPT TO:<bad recipient@example.test>", 553)
			c.command(`RCPT TO:<"bad" @example.test>`, 553)
			c.command(`RCPT TO:<"bad recipient"@example.test(comment)>`, 553)
			c.command("RCPT TO:<\"bad \tname\"@example.test>", 553)
			c.command(`RCPT TO:<bad>recipient@example.test>`, 501)
			c.command("DATA", 503)
			for _, recipient := range []string{`"Visible Name"@EXAMPLE.test`, `"Blind <@tag>"@example.test`, `"Quoted\" Name"@example.test`, `"Angle<only>"@example.test`} {
				c.command("RCPT TO:<"+recipient+">", 250)
			}
			sendEnvelopeTestData(t, c, "From: \"From <Name>\"@example.test\r\n"+
				"To: \"Visible Name\"@example.test\r\nSubject: Quoted SMTP\r\n\r\nSynthetic")
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			c.command(`MAIL FROM:<"From <Name>"@example.test>`, 250)
			c.command(`RCPT TO:<"Blind <@tag>"@example.test>`, 250)
			sendEnvelopeTestData(t, c, "From: \"From <Name>\"@example.test\r\n"+
				"To: \"Blind <@tag>\"@example.test\r\nX-Mailgun-Deliver-By: "+due.Format(time.RFC1123Z)+"\r\n\r\nSynthetic scheduled")
			c.command("QUIT", 221)
			queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
			if err != nil || len(queued) != 1 || !queued[0].Due.Equal(due) {
				t.Fatal("quoted SMTP recipient was not scheduled")
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			if message.From == nil || message.From.Address != "From <Name>@example.test" || message.ReturnPath != `"From <Name>"@example.test` {
				t.Errorf("quoted sender or return path was not preserved: %+v %q", message.From, message.ReturnPath)
			}
			var to, bcc []string
			for _, address := range message.To {
				to = append(to, address.Address)
			}
			for _, address := range message.Bcc {
				bcc = append(bcc, address.Address)
			}
			if !slices.Equal(to, []string{"Visible Name@example.test"}) || !slices.Equal(bcc, []string{"Blind <@tag>@example.test", `Quoted" Name@example.test`, "Angle<only>@example.test"}) {
				t.Errorf("recipient inspection: To=%q Bcc=%q", to, bcc)
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
			if fixture.other != "" {
				if queued, err := storage.ListScheduledEmails(context.Background(), fixture.other); err != nil || len(queued) != 0 {
					t.Fatal("scheduled capture crossed environments")
				}
			}
			if mode != "standalone" {
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				rows, err := db.Query(`SELECT Recipient FROM email_callback_jobs WHERE RecordID = ?`, items[0].ID)
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				got := map[string]bool{}
				for rows.Next() {
					var value string
					if err := rows.Scan(&value); err != nil {
						t.Fatal(err)
					}
					address, err := mail.ParseAddress(value)
					if err != nil || address.Name != "" {
						t.Fatal("callback recipient is not a valid addr-spec")
					}
					got[address.Address] = true
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				if len(got) != 4 || !got["Visible Name@EXAMPLE.test"] || !got["Blind <@tag>@example.test"] || !got[`Quoted" Name@example.test`] || !got["Angle<only>@example.test"] {
					t.Errorf("callback recipients = %v", got)
				}
			}
		})
	}
}
