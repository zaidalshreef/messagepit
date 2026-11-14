package smtpd

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func plainIdentityExchange(t *testing.T, c *sizeSMTPClient, authzid, username, password string, challenge bool) (int, string, string) {
	t.Helper()
	response := base64.StdEncoding.EncodeToString([]byte(authzid + "\x00" + username + "\x00" + password))
	if challenge {
		c.command("AUTH PLAIN", 334)
		if err := c.conn.PrintfLine("%s", response); err != nil {
			t.Fatal("SMTP authentication response failed")
		}
	} else if err := c.conn.PrintfLine("AUTH PLAIN %s", response); err != nil {
		t.Fatal("SMTP authentication command failed")
	}
	code, message, err := c.conn.ReadResponse(0)
	if err != nil {
		t.Fatal("SMTP authentication response was unreadable")
	}
	return code, message, response
}

func TestSMTPPlainAuthorizationIdentity(t *testing.T) {
	const username, password, other = "synthetic-auth-user", "synthetic-secret", "synthetic-foreign-identity"
	for _, challenge := range []bool{false, true} {
		for _, kind := range []string{"omitted", "matching", "different"} {
			t.Run(fmt.Sprintf("%s/challenge_%t", kind, challenge), func(t *testing.T) {
				var calls atomic.Int32
				observed := make(chan string, 1)
				server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
					AuthMechs: map[string]bool{"PLAIN": true},
					AuthHandler: func(_ net.Addr, _ string, user, pass, _ []byte) (bool, error) {
						calls.Add(1)
						return string(user) == username && string(pass) == password, nil
					},
					MsgIDHandler: func(_ net.Addr, _ string, _ []string, _ []byte, identity *string) (string, error) {
						if identity == nil {
							observed <- ""
						} else {
							observed <- *identity
						}
						return "synthetic", nil
					},
				}
				c := newSizeSMTPClient(t, server)
				authzid := ""
				if kind == "matching" {
					authzid = username
				} else if kind == "different" {
					authzid = other
				}
				code, message, _ := plainIdentityExchange(t, c, authzid, username, password, challenge)
				want := 235
				if kind == "different" {
					want = 535
				}
				if code != want || strings.Contains(message, username) || strings.Contains(message, password) || strings.Contains(message, other) {
					t.Fatalf("unexpected or unsafe authentication response: code %d, want %d", code, want)
				}
				if kind == "different" {
					if calls.Load() != 0 {
						t.Fatal("a different authorization identity reached the verifier")
					}
					c.command("MAIL FROM:<sender@example.test>", 530)
					authExchange(t, c, "PLAIN", username, password, 235)
				}
				c.command("MAIL FROM:<sender@example.test>", 250)
				c.command("RCPT TO:<recipient@example.test>", 250)
				sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic")
				if got := <-observed; got != username || calls.Load() != 1 {
					t.Fatal("authentication retry retained the wrong identity")
				}
				c.command("QUIT", 221)
			})
		}
	}
}

func TestSMTPPlainAuthorizationCaptureModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open"} {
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
			const username, password = "synthetic-user", "synthetic-password"
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
				AuthMechs: map[string]bool{"PLAIN": true}, MsgIDHandler: mailHandler,
				AuthHandler: func(_ net.Addr, _ string, user, pass, _ []byte) (bool, error) {
					return string(user) == username && string(pass) == password, nil
				},
			}
			c := newSizeSMTPClient(t, server)
			if code, _, _ := plainIdentityExchange(t, c, "different-identity", username, password, true); code != 535 {
				t.Fatalf("different authorization identity returned %d, want 535", code)
			}
			c.command("MAIL FROM:<sender@example.test>", 530)
			if code, _, _ := plainIdentityExchange(t, c, username, username, password, false); code != 235 {
				t.Fatal("matching identity did not authenticate after rejection")
			}
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic")
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 || fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("SMTP authentication retry crossed environments or lost capture")
			}
		})
	}
}

func TestSMTPPlainAuthorizationScopedToken(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	ctx := context.Background()
	token, secret, err := storage.IssueServiceToken(ctx, fixture.environment, "SMTP auth identity", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := storage.IssueServiceToken(ctx, fixture.other, "Other environment", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	username, otherIdentity := "mpt_"+token.ID, "mpt_"+other.ID
	mapped := make(chan string, 3)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
		AuthMechs: map[string]bool{"PLAIN": true}, AuthHandler: authHandler, MsgIDHandler: mailHandler,
		AuthIdentity: func(value []byte) string {
			identity := scopedSMTPIdentity(value)
			mapped <- identity
			return identity
		},
	}
	send := func(c *sizeSMTPClient) {
		t.Helper()
		c.command("MAIL FROM:<sender@example.test>", 250)
		c.command("RCPT TO:<recipient@example.test>", 250)
		sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Scoped auth\r\n\r\nSynthetic")
	}
	c := newSizeSMTPClient(t, server)
	if code, _, _ := plainIdentityExchange(t, c, otherIdentity, username, secret, false); code != 535 {
		t.Fatalf("cross-environment authorization identity returned %d, want 535", code)
	}
	c.command("MAIL FROM:<sender@example.test>", 530)
	if code, _, _ := plainIdentityExchange(t, c, username, username, secret, false); code != 235 {
		t.Fatal("matching scoped identity did not authenticate after rejection")
	}
	if <-mapped != username {
		t.Fatal("matching scoped identity was mapped incorrectly")
	}
	send(c)
	c.command("QUIT", 221)
	for _, authzid := range []string{"", secret} {
		c = newSizeSMTPClient(t, server)
		if code, _, _ := plainIdentityExchange(t, c, authzid, secret, secret, false); code != 235 {
			t.Fatal("scoped secret-as-username authentication failed")
		}
		if <-mapped != username {
			t.Fatal("scoped secret-as-username was not mapped to its token ID")
		}
		send(c)
		c.command("QUIT", 221)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 3 || len(smtpAPIMessages(t, fixture.other)) != 0 {
		t.Fatal("scoped authentication crossed environments or lost captures")
	}
	for _, item := range items {
		if item.Username != "smtp" || strings.Contains(item.Username, secret) {
			t.Fatal("scoped identity mapping exposed a credential or changed identity")
		}
	}
	if err := storage.RevokeServiceToken(ctx, fixture.environment, token.ID); err != nil {
		t.Fatal(err)
	}
	c = newSizeSMTPClient(t, server)
	if code, _, _ := plainIdentityExchange(t, c, "", username, secret, false); code != 535 {
		t.Fatal("revoked scoped token authenticated")
	}
	c.command("MAIL FROM:<sender@example.test>", 530)
	c.command("QUIT", 221)
}
