package smtpd

import (
	"context"
	"encoding/base64"
	"net"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

// The shared listener fixture does not wait for its session goroutine.
func newGreetingControlClient(t *testing.T, server *Server) *sizeSMTPClient {
	t.Helper()
	c := newSizeSMTPClient(t, server)
	t.Cleanup(func() {
		_ = c.conn.Close()
		deadline := time.Now().Add(time.Second)
		for atomic.LoadInt32(&server.openSessions) != 0 {
			if time.Now().After(deadline) {
				t.Error("SMTP session did not stop")
				return
			}
			runtime.Gosched()
		}
	})
	return c
}

func TestSMTPGreetingControlReproducer(t *testing.T) {
	for _, verb := range []string{"HELO", "EHLO"} {
		for _, tc := range []struct{ name, control string }{
			{"carriage-return", "\r"}, {"nul", "\x00"}, {"escape", "\x1b"}, {"delete", "\x7f"}, {"unicode-control", "\u0085"},
		} {
			t.Run(verb+"/"+tc.name, func(t *testing.T) {
				observed := make(chan observedEnvelope, 2)
				server := &Server{Hostname: "localhost", DisableReverseDNS: true, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
					observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
					return nil
				}}
				c := newGreetingControlClient(t, server)
				c.command("MAIL FROM:<sender@example.test>", 250)
				c.command("RCPT TO:<recipient@example.test>", 250)
				if err := c.conn.PrintfLine("%s", verb+" client.example"+tc.control+"forged-marker"); err != nil {
					t.Fatal("greeting write failed")
				}
				code, response, err := c.conn.ReadResponse(501)
				if err != nil || code != 501 || strings.Contains(response, "forged-marker") || strings.ContainsAny(response, "\r\x00\x1b\x7f\u0085") {
					t.Fatal("control-bearing greeting was accepted or echoed")
				}
				sendEnvelopeTestData(t, c, "Synthetic")
				got := <-observed
				if got.from != "sender@example.test" || len(got.to) != 1 || got.to[0] != "recipient@example.test" || !strings.Contains(got.data, "Received: from client.example.test ") || strings.Contains(got.data, "forged-marker") {
					t.Fatal("rejected greeting changed the transaction or received trace")
				}
				// Legacy text and horizontal whitespace remain usable.
				c.command(strings.ToLower(verb)+" [127.0.0.1]\tlegacy-client", 250)
				c.command("MAIL FROM:<new@example.test>", 250)
				c.command("RCPT TO:<new@example.test>", 250)
				sendEnvelopeTestData(t, c, "Synthetic")
				got = <-observed
				if got.from != "new@example.test" || len(got.to) != 1 || got.to[0] != "new@example.test" || !strings.Contains(got.data, "[127.0.0.1]\tlegacy-client") {
					t.Fatal("session did not recover for a tolerated legacy greeting")
				}
				c.command("QUIT", 221)
			})
		}
	}
}

func TestSMTPGreetingControlCaptureModes(t *testing.T) {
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
			trace := make(chan string, 1)
			server := &Server{Hostname: "localhost", DisableReverseDNS: true,
				MsgIDHandler: func(addr net.Addr, from string, to []string, data []byte, user *string) (string, error) {
					id, err := mailHandler(addr, from, to, data, user)
					if err == nil {
						trace <- string(data)
					}
					return id, err
				},
			}
			var plain string
			if mode == "local" {
				token, secret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "SMTP greeting controls", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
				plain = base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + token.ID + "\x00" + secret))
			}
			c := newGreetingControlClient(t, server)
			if plain != "" {
				c.command("AUTH PLAIN "+plain, 235)
			}
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command("HELO bad.example\rforged-marker", 501)
			c.command("EHLO bad.example\x00forged-marker", 501)
			sendEnvelopeTestData(t, c, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Greeting controls\r\n\r\nSynthetic")
			c.command("QUIT", 221)
			if raw := <-trace; !strings.Contains(raw, "Received: from client.example.test ") || strings.Contains(raw, "forged-marker") {
				t.Fatal("unsafe greeting entered the capture trace")
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 || fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture scope changed after a rejected greeting")
			}
			message, err := storage.ReadMessage(items[0].ID)
			wantUser := ""
			if mode == "local" {
				wantUser = "smtp"
			}
			if err != nil || message.ReturnPath != "sender@example.test" || message.Username != wantUser {
				t.Fatal("capture or authentication changed after a rejected greeting")
			}
		})
	}
}

func TestSMTPGreetingControlDebugLogs(t *testing.T) {
	previousDebug := Debug
	Debug = true
	t.Cleanup(func() { Debug = previousDebug })
	var mu sync.Mutex
	var lines []string
	logLine := func(_, _, line string) {
		mu.Lock()
		lines = append(lines, line)
		mu.Unlock()
	}
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, LogRead: logLine, LogWrite: func(_, _, _ string) {}}
	c := newGreetingControlClient(t, server)
	c.command("HELO bad.example\x1bforged-marker", 501)
	c.command("EHLO bad.example\rforged-marker", 501)
	c.command("NOOP", 250)
	c.command("QUIT", 221)
	mu.Lock()
	defer mu.Unlock()
	logged := strings.Join(lines, "\n")
	if strings.Contains(logged, "forged-marker") || strings.ContainsAny(logged, "\x1b\r") {
		t.Fatal("SMTP debug logs retained a control-bearing greeting")
	}
	if !strings.Contains(logged, "NOOP") {
		t.Fatal("ordinary SMTP debug logging changed")
	}
}
