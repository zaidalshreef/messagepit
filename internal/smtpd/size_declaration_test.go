package smtpd

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

type sizeSMTPClient struct {
	t    *testing.T
	conn *textproto.Conn
}

type trackedSMTPListener struct {
	net.Listener
	sessionClosed chan struct{}
	once          sync.Once
}

func (l *trackedSMTPListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &trackedSMTPConn{Conn: conn, closed: l.sessionClosed, once: &l.once}, nil
}

type trackedSMTPConn struct {
	net.Conn
	closed chan struct{}
	once   *sync.Once
}

func (c *trackedSMTPConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { close(c.closed) })
	return err
}

func newSizeSMTPClient(t *testing.T, server *Server) *sizeSMTPClient {
	t.Helper()
	base, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := &trackedSMTPListener{Listener: base, sessionClosed: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if err != nil {
		_ = listener.Close()
		<-done
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c := &sizeSMTPClient{t: t, conn: textproto.NewConn(conn)}
	t.Cleanup(func() {
		_ = c.conn.Close()
		_ = listener.Close()
		<-done
		select {
		case <-listener.sessionClosed:
		case <-time.After(5 * time.Second):
			t.Error("SMTP session did not stop")
		}
	})
	if _, _, err := c.conn.ReadResponse(220); err != nil {
		t.Fatalf("SMTP greeting failed: %v", err)
	}
	c.command("EHLO client.example.test", 250)
	return c
}

func (c *sizeSMTPClient) command(command string, want int) {
	c.t.Helper()
	if err := c.conn.PrintfLine("%s", command); err != nil {
		c.t.Fatalf("SMTP command write failed: %v", err)
	}
	code, _, err := c.conn.ReadResponse(want)
	if err != nil || code != want {
		verb, _, _ := strings.Cut(command, " ")
		c.t.Fatalf("SMTP %s returned %d: %v, want %d", verb, code, err, want)
	}
}

func TestSMTPSizeDeclarationProtocol(t *testing.T) {
	for _, tc := range []struct {
		params string
		want   int
	}{
		{"SIZE=0", 250},
		{"sIzE=00000000000000000100", 250},
		{"SIZE=101", 552},
		{"SIZE=18446744073709551615", 552},
		{"SIZE=000000000000000000000", 501},
		{"SIZE=-1", 501},
		{"SIZE=+1", 501},
		{"SIZE=1.0", 501},
		{"SIZE=", 501},
		{"SIZE", 501},
		{"SIZE=1 SIZE=2", 501},
		{"sIzE=1,BODY=8BITMIME,SIZE=2", 501},
		{"BODY=8BITMIME,SIZE=100", 250},
		{"SIZE=100 BODY=8BITMIME", 250},
	} {
		t.Run(tc.params, func(t *testing.T) {
			c := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 100})
			c.command("MAIL FROM:<sender@example.test> "+tc.params, tc.want)
			if tc.want != 250 {
				c.command("RCPT TO:<recipient@example.test>", 503)
			}
			c.command("QUIT", 221)
		})
	}
	t.Run("unlimited 20-digit value", func(t *testing.T) {
		c := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true})
		c.command("MAIL FROM:<sender@example.test> SIZE=99999999999999999999", 250)
		c.command("QUIT", 221)
	})
}

func TestSMTPSizeDeclarationCaptureAndRecovery(t *testing.T) {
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
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 512, MsgIDHandler: mailHandler}
			var secret, username string
			if mode == "local" {
				token, issued, err := storage.IssueServiceToken(context.Background(), fixture.environment, "size SMTP writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				secret, username = issued, "mpt_"+token.ID
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			c := newSizeSMTPClient(t, server)
			if mode == "local" {
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + secret))
				c.command("AUTH PLAIN "+encoded, 235)
			}
			c.command("MAIL FROM:<old@example.test> SIZE=100", 250)
			c.command("MAIL FROM:<invalid@example.test> SIZE=-1", 501)
			c.command("RCPT TO:<leak@example.test>", 503)
			c.command("DATA", 503)
			c.command("MAIL FROM:<large@example.test> SIZE=99999999999999999999", 552)
			c.command("RCPT TO:<leak@example.test>", 503)
			c.command("MAIL FROM:<sender@example.test> SIZE=32", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command("DATA", 354)
			oversized := c.conn.DotWriter()
			if _, err := io.WriteString(oversized, strings.Repeat("x", 600)+"\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := oversized.Close(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.conn.ReadResponse(552); err != nil {
				t.Fatalf("oversized SMTP DATA was not rejected: %v", err)
			}
			c.command("RCPT TO:<leak@example.test>", 503)
			c.command("MAIL FROM:<sender@example.test> BODY=8BITMIME SIZE=00000000000000000064", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command("DATA", 354)
			writer := c.conn.DotWriter()
			if _, err := io.WriteString(writer, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Size protocol\r\n\r\nSynthetic\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.conn.ReadResponse(250); err != nil {
				t.Fatalf("valid SMTP DATA rejected: %v", err)
			}
			c.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures after invalid declarations", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.ReturnPath != "sender@example.test" || message.Subject != "Size protocol" {
				t.Fatal("the rejected sender leaked into the accepted capture")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("SMTP capture crossed environments")
			}
			if mode == "local" {
				viewer, viewerSecret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "size SMTP viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, AuthHandler: authHandler, AuthIdentity: scopedSMTPIdentity, AuthRequired: true, AuthMechs: map[string]bool{"PLAIN": true}})
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + viewer.ID + "\x00" + viewerSecret))
				unauthorized.command("AUTH PLAIN "+encoded, 535)
				unauthorized.command("MAIL FROM:<sender@example.test> SIZE=1", 530)
				unauthorized.command("QUIT", 221)
			}
		})
	}
}

func TestSMTPSizeDeclarationFailureDoesNotEchoInput(t *testing.T) {
	c := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 100})
	marker := "private-size-marker"
	command := fmt.Sprintf("MAIL FROM:<sender@example.test> SIZE=%s", marker)
	if err := c.conn.PrintfLine("%s", command); err != nil {
		t.Fatal(err)
	}
	_, message, err := c.conn.ReadResponse(501)
	if err != nil || strings.Contains(message, marker) {
		t.Fatal("invalid declaration was not rejected without echoing input")
	}
	c.command("QUIT", 221)
}

func TestSMTPSizeDeclarationPreservesActiveRecipientTransaction(t *testing.T) {
	observed := make(chan observedEnvelope, 1)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 512, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
		observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
		return nil
	}}
	c := newSizeSMTPClient(t, server)
	c.command("MAIL FROM:<first@example.test> SIZE=100", 250)
	c.command("RCPT TO:<recipient@example.test>", 250)
	c.command("MAIL FROM:<replacement@example.test> SIZE=-1", 503)
	c.command("DATA", 354)
	w := c.conn.DotWriter()
	if _, err := io.WriteString(w, "Synthetic\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.conn.ReadResponse(250); err != nil {
		t.Fatalf("the active transaction was not retained: %v", err)
	}
	got := <-observed
	if got.from != "first@example.test" || len(got.to) != 1 || got.to[0] != "recipient@example.test" {
		t.Fatal("rejected second MAIL modified the active envelope")
	}
	c.command("QUIT", 221)
}
