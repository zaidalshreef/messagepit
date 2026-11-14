package smtpd

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net"
	"net/textproto"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

// This test verifier knows only synthetic credentials. The application's hashed
// service-token verifier does not support CRAM-MD5.
func syntheticCRAMVerifier(username, secret string) AuthHandler {
	return func(_ net.Addr, mechanism string, user, digest, challenge []byte) (bool, error) {
		mac := hmac.New(md5.New, []byte(secret))
		_, _ = mac.Write(challenge)
		return mechanism == "CRAM-MD5" && string(user) == username && len(challenge) > 0 &&
			hmac.Equal(digest, []byte(hex.EncodeToString(mac.Sum(nil)))), nil
	}
}

func TestSMTPAuthCRAMCaptureModesAndRevocation(t *testing.T) {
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
			username, secret, tokenID := "synthetic-user", "synthetic-password", ""
			if mode == "local" {
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "CRAM test", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				// Exercise the same sensitive username form accepted by scopedSMTPIdentity.
				username, secret, tokenID = issued, issued, token.ID
			}
			verify := syntheticCRAMVerifier(username, secret)
			var mu sync.Mutex
			var lines, responses []string
			handler := func(addr net.Addr, mechanism string, user, digest, challenge []byte) (bool, error) {
				mu.Lock()
				responses = append(responses, base64.StdEncoding.EncodeToString([]byte(string(user)+" "+string(digest))))
				mu.Unlock()
				ok, err := verify(addr, mechanism, user, digest, challenge)
				if !ok || err != nil || mode != "local" {
					return ok, err
				}
				_, err = serviceauth.Authenticate(context.Background(), secret)
				return err == nil, nil
			}
			identities := make(chan string, 2)
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
				AuthMechs: map[string]bool{"CRAM-MD5": true}, AuthHandler: handler,
				LogRead: func(_, _, line string) {
					mu.Lock()
					lines = append(lines, line)
					mu.Unlock()
				},
				MsgIDHandler: func(addr net.Addr, from string, to []string, data []byte, user *string) (string, error) {
					id, err := mailHandler(addr, from, to, data, user)
					if err == nil {
						if user == nil {
							identities <- ""
						} else {
							identities <- *user
						}
					}
					return id, err
				},
			}
			if mode == "local" {
				server.AuthIdentity = scopedSMTPIdentity
			}
			c := newSizeSMTPClient(t, server)
			authExchange(t, c, "CRAM-MD5", username, "wrong-password", 535)
			c.command("MAIL FROM:<sender@example.test>", 530)
			authExchange(t, c, "CRAM-MD5", username, secret, 235)
			c.command("AUTH CRAM-MD5", 503)
			for _, sender := range []string{"first", "second"} {
				c.command("MAIL FROM:<"+sender+"@example.test>", 250)
				c.command("RCPT TO:<"+sender+"@example.test>", 250)
				sendEnvelopeTestData(t, c, "From: "+sender+"@example.test\r\nTo: "+sender+"@example.test\r\nSubject: CRAM "+sender+"\r\n\r\nSynthetic")
				if sender == "first" {
					c.command("RSET", 250)
				}
			}
			wantIdentity, wantStoredUser := username, username
			if mode == "local" {
				wantIdentity, wantStoredUser = "mpt_"+tokenID, "smtp"
			} else if mode == "open" {
				wantStoredUser = ""
			}
			for i := 0; i < 2; i++ {
				if got := <-identities; got != wantIdentity {
					t.Fatal("capture received the wrong or unsanitized identity")
				}
			}
			if mode == "local" {
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, tokenID); err != nil {
					t.Fatal(err)
				}
				c.command("MAIL FROM:<revoked@example.test>", 250)
				c.command("RCPT TO:<revoked@example.test>", 250)
				c.command("DATA", 354)
				writer := c.conn.DotWriter()
				if _, err := io.WriteString(writer, "From: revoked@example.test\r\nTo: revoked@example.test\r\n\r\nSynthetic\r\n"); err != nil {
					t.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				code, _, err := c.conn.ReadResponse(0)
				if err != nil || code < 400 || code > 599 {
					t.Fatal("revoked identity was able to capture")
				}
			}
			c.command("QUIT", 221)
			fresh := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true, AuthMechs: map[string]bool{"CRAM-MD5": true}, AuthHandler: handler})
			fresh.command("MAIL FROM:<sender@example.test>", 530)
			if mode == "local" {
				authExchange(t, fresh, "CRAM-MD5", username, secret, 535)
				fresh.command("MAIL FROM:<sender@example.test>", 530)
			}
			fresh.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 || fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("unexpected number or scope of captures")
			}
			seen := map[string]bool{}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || message.Username != wantStoredUser || len(message.To) != 1 || message.To[0].Address != message.ReturnPath {
					t.Fatal("stored capture retained the wrong identity or recipient")
				}
				seen[message.ReturnPath] = true
			}
			if !reflect.DeepEqual(seen, map[string]bool{"first@example.test": true, "second@example.test": true}) {
				t.Fatal("transactions did not retain separate envelopes")
			}
			mu.Lock()
			defer mu.Unlock()
			logged := strings.Join(lines, "\n")
			if strings.Contains(logged, secret) {
				t.Fatal("SMTP log retained the synthetic secret")
			}
			for _, response := range responses {
				if strings.Contains(logged, response) {
					t.Fatal("SMTP log retained a CRAM response")
				}
			}
		})
	}
}

func TestSMTPAuthCRAMSTARTTLSResetsIdentity(t *testing.T) {
	for _, required := range []bool{false, true} {
		name := "optional"
		if required {
			name = "required"
		}
		t.Run(name, func(t *testing.T) {
			captures := make(chan observedEnvelope, 1)
			before := syntheticCRAMVerifier("before", "synthetic-password")
			after := syntheticCRAMVerifier("after", "synthetic-password")
			server := &Server{AuthRequired: required, AuthMechs: map[string]bool{"CRAM-MD5": true},
				AuthHandler: func(addr net.Addr, mech string, user, digest, challenge []byte) (bool, error) {
					ok, err := before(addr, mech, user, digest, challenge)
					if ok || err != nil {
						return ok, err
					}
					return after(addr, mech, user, digest, challenge)
				},
				MsgIDHandler: func(_ net.Addr, from string, to []string, data []byte, user *string) (string, error) {
					identity := ""
					if user != nil {
						identity = *user
					}
					captures <- observedEnvelope{from: from, to: append([]string(nil), to...), username: identity}
					return "synthetic", nil
				},
			}
			client, conn, roots := startTLSServer(t, server)
			smtpReply(t, client, "EHLO before.example.test", 250)
			authExchange(t, &sizeSMTPClient{t: t, conn: client}, "CRAM-MD5", "before", "synthetic-password", 235)
			smtpReply(t, client, "MAIL FROM:<old@example.test>", 250)
			smtpReply(t, client, "RCPT TO:<old@example.test>", 250)
			smtpReply(t, client, "STARTTLS", 220)
			secure := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
			if err := secure.Handshake(); err != nil {
				t.Fatal("verified TLS handshake failed")
			}
			client = textproto.NewConn(secure)
			smtpReply(t, client, "EHLO after.example.test", 250)
			authExchange(t, &sizeSMTPClient{t: t, conn: client}, "CRAM-MD5", "before", "wrong-password", 535)
			if required {
				smtpReply(t, client, "MAIL FROM:<unauthenticated@example.test>", 530)
				authExchange(t, &sizeSMTPClient{t: t, conn: client}, "CRAM-MD5", "after", "synthetic-password", 235)
			}
			smtpReply(t, client, "RCPT TO:<stale@example.test>", 503)
			smtpReply(t, client, "MAIL FROM:<new@example.test>", 250)
			smtpReply(t, client, "RCPT TO:<new@example.test>", 250)
			smtpReply(t, client, "DATA", 354)
			smtpReply(t, client, "Subject: synthetic\r\n\r\nbody\r\n.", 250)
			smtpReply(t, client, "QUIT", 221)
			got := <-captures
			wantIdentity := ""
			if required {
				wantIdentity = "after"
			}
			if got.username != wantIdentity || got.from != "new@example.test" || !reflect.DeepEqual(got.to, []string{"new@example.test"}) {
				t.Fatal("STARTTLS retained an earlier identity or transaction")
			}
		})
	}
}

func TestSMTPAuthCRAMConcurrentSessionIsolation(t *testing.T) {
	captures := make(chan observedEnvelope, 2)
	first := syntheticCRAMVerifier("first-user", "first-password")
	second := syntheticCRAMVerifier("second-user", "second-password")
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
		AuthMechs: map[string]bool{"CRAM-MD5": true},
		AuthHandler: func(addr net.Addr, mechanism string, user, digest, challenge []byte) (bool, error) {
			ok, err := first(addr, mechanism, user, digest, challenge)
			if ok || err != nil {
				return ok, err
			}
			return second(addr, mechanism, user, digest, challenge)
		},
		MsgIDHandler: func(_ net.Addr, from string, to []string, _ []byte, user *string) (string, error) {
			identity := ""
			if user != nil {
				identity = *user
			}
			captures <- observedEnvelope{from: from, to: append([]string(nil), to...), username: identity}
			return "synthetic", nil
		},
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	dial := func() *sizeSMTPClient {
		t.Helper()
		conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		client := &sizeSMTPClient{t: t, conn: textproto.NewConn(conn)}
		t.Cleanup(func() { _ = client.conn.Close() })
		if _, _, err := client.conn.ReadResponse(220); err != nil {
			t.Fatal("SMTP greeting failed")
		}
		client.command("EHLO client.example.test", 250)
		return client
	}
	c1, c2 := dial(), dial()
	authExchange(t, c1, "CRAM-MD5", "first-user", "first-password", 235)
	c2.command("MAIL FROM:<premature@example.test>", 530)
	authExchange(t, c2, "CRAM-MD5", "second-user", "wrong-password", 535)
	c2.command("MAIL FROM:<premature@example.test>", 530)
	authExchange(t, c2, "CRAM-MD5", "second-user", "second-password", 235)
	c1.command("MAIL FROM:<first@example.test>", 250)
	c2.command("MAIL FROM:<second@example.test>", 250)
	c1.command("RCPT TO:<first@example.test>", 250)
	c2.command("RCPT TO:<second@example.test>", 250)
	sendEnvelopeTestData(t, c1, "first")
	sendEnvelopeTestData(t, c2, "second")
	c1.command("QUIT", 221)
	c2.command("QUIT", 221)
	want := []observedEnvelope{
		{from: "first@example.test", to: []string{"first@example.test"}, username: "first-user"},
		{from: "second@example.test", to: []string{"second@example.test"}, username: "second-user"},
	}
	for _, expected := range want {
		if got := <-captures; !reflect.DeepEqual(got, expected) {
			t.Fatal("concurrent SMTP sessions crossed identities or envelopes")
		}
	}
}
