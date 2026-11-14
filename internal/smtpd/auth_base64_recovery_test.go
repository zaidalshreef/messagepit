package smtpd

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/textproto"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func withEmbeddedCR(encoded string) string {
	return encoded[:4] + "\r" + encoded[4:]
}

func TestSMTPAuthEmbeddedCRRejectedAndRecoverable(t *testing.T) {
	for _, tc := range []struct{ name, mechanism, step string }{
		{"plain-initial", "PLAIN", "initial"},
		{"plain-challenge", "PLAIN", "challenge"},
		{"login-initial-user", "LOGIN", "initial-user"},
		{"login-challenge-user", "LOGIN", "challenge-user"},
		{"login-password", "LOGIN", "password"},
		{"cram-response", "CRAM-MD5", "response"},
	} {
		for _, position := range []string{"leading", "embedded", "trailing"} {
			t.Run(tc.name+"/"+position, func(t *testing.T) {
				const username, secret = "synthetic-user", "synthetic-password"
				encode := base64.StdEncoding.EncodeToString
				withCR := func(value string) string {
					switch position {
					case "leading":
						return "\r" + value
					case "trailing":
						return value + "\r"
					default:
						return withEmbeddedCR(value)
					}
				}
				var calls atomic.Int32
				observed := make(chan string, 1)
				cram := syntheticCRAMVerifier(username, secret)
				server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
					AuthMechs: map[string]bool{"PLAIN": true, "LOGIN": true, "CRAM-MD5": true},
					AuthHandler: func(addr net.Addr, mechanism string, user, password, challenge []byte) (bool, error) {
						calls.Add(1)
						if mechanism == "CRAM-MD5" {
							return cram(addr, mechanism, user, password, challenge)
						}
						return string(user) == username && string(password) == secret, nil
					},
					MsgIDHandler: func(_ net.Addr, _ string, _ []string, _ []byte, user *string) (string, error) {
						if user == nil {
							observed <- ""
						} else {
							observed <- *user
						}
						return "synthetic", nil
					},
				}
				c := newSizeSMTPClient(t, server)
				var response string
				switch tc.step {
				case "initial":
					response = authExchangeLine(t, c, "AUTH PLAIN "+withCR(encode([]byte("\x00"+username+"\x00"+secret))), 501)
				case "challenge":
					authExchangeLine(t, c, "AUTH PLAIN", 334)
					response = authExchangeLine(t, c, withCR(encode([]byte("\x00"+username+"\x00"+secret))), 501)
				case "initial-user":
					response = authExchangeLine(t, c, "AUTH LOGIN "+withCR(encode([]byte(username))), 501)
				case "challenge-user":
					authExchangeLine(t, c, "AUTH LOGIN", 334)
					response = authExchangeLine(t, c, withCR(encode([]byte(username))), 501)
				case "password":
					authExchangeLine(t, c, "AUTH LOGIN", 334)
					authExchangeLine(t, c, encode([]byte(username)), 334)
					response = authExchangeLine(t, c, withCR(encode([]byte(secret))), 501)
				case "response":
					challenge := authExchangeLine(t, c, "AUTH CRAM-MD5", 334)
					decoded, err := base64.StdEncoding.DecodeString(challenge)
					if err != nil {
						t.Fatal("invalid synthetic challenge")
					}
					mac := hmac.New(md5.New, []byte(secret))
					_, _ = mac.Write(decoded)
					response = authExchangeLine(t, c, withCR(encode([]byte(username+" "+hex.EncodeToString(mac.Sum(nil))))), 501)
				}
				if strings.Contains(response, username) || strings.Contains(response, secret) || calls.Load() != 0 {
					t.Fatal("malformed authentication reached the handler or echoed credentials")
				}
				c.command("MAIL FROM:<sender@example.test>", 530)
				authExchange(t, c, tc.mechanism, username, secret, 235)
				c.command("MAIL FROM:<sender@example.test>", 250)
				c.command("RCPT TO:<recipient@example.test>", 250)
				sendEnvelopeTestData(t, c, "Synthetic")
				if <-observed != username || calls.Load() != 1 {
					t.Fatal("valid authentication did not recover with the correct identity")
				}
				c.command("QUIT", 221)
			})
		}
	}
}

func TestSMTPAuthEmbeddedCRCaptureModes(t *testing.T) {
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
			username, secret := "synthetic-user", "synthetic-password"
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
				AuthMechs: map[string]bool{"PLAIN": true}, MsgIDHandler: mailHandler}
			if mode == "local" {
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "SMTP auth base64", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				username, secret = "mpt_"+token.ID, issued
				server.AuthHandler, server.AuthIdentity = authHandler, scopedSMTPIdentity
			} else {
				server.AuthHandler = func(_ net.Addr, _ string, user, password, _ []byte) (bool, error) {
					return string(user) == username && string(password) == secret, nil
				}
			}
			c := newSizeSMTPClient(t, server)
			encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + secret))
			c.command("AUTH PLAIN "+withEmbeddedCR(encoded), 501)
			c.command("MAIL FROM:<sender@example.test>", 530)
			authExchange(t, c, "PLAIN", username, secret, 235)
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Auth base64\r\n\r\nSynthetic")
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 || fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("authentication recovery produced an unexpected or cross-environment capture")
			}
			message, err := storage.ReadMessage(items[0].ID)
			wantUser := username
			if mode == "open" {
				wantUser = ""
			} else if mode == "local" {
				wantUser = "smtp"
			}
			if err != nil || message.Username != wantUser || message.ReturnPath != "sender@example.test" {
				t.Fatal("capture retained the wrong authenticated identity")
			}
		})
	}
}

func TestSMTPAuthExtraCRWithoutInitialResponse(t *testing.T) {
	for _, mechanism := range []string{"PLAIN", "LOGIN", "CRAM-MD5"} {
		t.Run(mechanism, func(t *testing.T) {
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
				AuthMechs: map[string]bool{mechanism: true, "PLAIN": true},
				AuthHandler: func(_ net.Addr, _ string, user, password, _ []byte) (bool, error) {
					return string(user) == "synthetic-user" && string(password) == "synthetic-password", nil
				},
			}
			c := newSizeSMTPClient(t, server)
			c.command("AUTH "+mechanism+" \r", 501)
			c.command("MAIL FROM:<sender@example.test>", 530)
			authExchange(t, c, "PLAIN", "synthetic-user", "synthetic-password", 235)
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("QUIT", 221)
		})
	}
}

func TestSMTPAuthEmbeddedCRAfterSTARTTLS(t *testing.T) {
	server := &Server{TLSRequired: true, AuthRequired: true, AuthMechs: map[string]bool{"PLAIN": true},
		AuthHandler: func(_ net.Addr, _ string, user, password, _ []byte) (bool, error) {
			return string(user) == "synthetic-user" && string(password) == "synthetic-password", nil
		}}
	client, conn, roots := startTLSServer(t, server)
	smtpReply(t, client, "EHLO client.example.test", 250)
	encoded := base64.StdEncoding.EncodeToString([]byte("\x00synthetic-user\x00synthetic-password"))
	smtpReply(t, client, "AUTH PLAIN "+withEmbeddedCR(encoded), 530)
	smtpReply(t, client, "STARTTLS", 220)
	secure := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err := secure.Handshake(); err != nil {
		t.Fatal("verified TLS handshake failed")
	}
	client = textproto.NewConn(secure)
	smtpReply(t, client, "EHLO client.example.test", 250)
	smtpReply(t, client, "AUTH PLAIN "+withEmbeddedCR(encoded), 501)
	smtpReply(t, client, "MAIL FROM:<sender@example.test>", 530)
	smtpReply(t, client, "AUTH PLAIN "+encoded, 235)
	smtpReply(t, client, "MAIL FROM:<sender@example.test>", 250)
	smtpReply(t, client, "QUIT", 221)
}
