package smtpd

import (
	"bytes"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/sirupsen/logrus"
)

func TestSMTPPlainAuthorizationIdentityLogging(t *testing.T) {
	previousDebug := Debug
	Debug = true
	defer func() { Debug = previousDebug }()
	const username, password, other = "synthetic-auth-user", "synthetic-secret", "synthetic-foreign-identity"
	var mu sync.Mutex
	var lines []string
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
		AuthMechs: map[string]bool{"PLAIN": true},
		AuthHandler: func(_ net.Addr, _ string, user, pass, _ []byte) (bool, error) {
			return string(user) == username && string(pass) == password, nil
		},
		LogRead:  func(_, _, line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() },
		LogWrite: func(_, _, line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() },
	}
	client, remote := net.Pipe()
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); server.newSession(remote).serve() }()
	defer func() { _ = client.Close(); <-done }()
	c := &sizeSMTPClient{t: t, conn: textproto.NewConn(client)}
	if _, _, err := c.conn.ReadResponse(220); err != nil {
		t.Fatal("SMTP greeting failed")
	}
	c.command("EHLO client.example.test", 250)
	code, _, rejected := plainIdentityExchange(t, c, other, username, password, false)
	if code != 535 {
		t.Fatal("different authorization identity was not rejected")
	}
	code, _, accepted := plainIdentityExchange(t, c, username, username, password, true)
	if code != 235 {
		t.Fatal("matching authorization identity did not authenticate")
	}
	c.command("NOOP", 250)
	c.command("QUIT", 221)
	_ = client.Close()
	<-done
	mu.Lock()
	joined := strings.Join(lines, "\n")
	mu.Unlock()
	for _, secret := range []string{username, password, other, rejected, accepted} {
		if strings.Contains(joined, secret) {
			t.Fatal("SMTP protocol logging disclosed authentication data")
		}
	}
	if !strings.Contains(joined, "NOOP") {
		t.Fatal("ordinary SMTP commands were not logged")
	}
}

type synchronizedSMTPLog struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *synchronizedSMTPLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}

func (b *synchronizedSMTPLog) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.String()
}

func TestSMTPPlainAuthorizationHandlerLogging(t *testing.T) {
	oldCredentials, oldOpen, oldLocal, oldDebug := auth.SMTPCredentials, config.OpenWorkspace, config.LocalAuth, Debug
	t.Cleanup(func() {
		auth.SMTPCredentials, config.OpenWorkspace, config.LocalAuth, Debug = oldCredentials, oldOpen, oldLocal, oldDebug
	})
	config.OpenWorkspace, config.LocalAuth, Debug = false, false, true
	const username, password, other = "private-synthetic-authcid", "private-synthetic-secret", "private-synthetic-authzid"
	if err := auth.SetSMTPAuth(username + ":" + password); err != nil {
		t.Fatal("synthetic SMTP credentials could not be configured")
	}
	log := logger.Log()
	previousLevel, previousOutput := log.GetLevel(), log.Out
	var output synchronizedSMTPLog
	log.SetOutput(&output)
	log.SetLevel(logrus.DebugLevel)
	t.Cleanup(func() { log.SetLevel(previousLevel); log.SetOutput(previousOutput) })
	newServer := func(handler AuthHandler) *Server {
		return &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
			AuthMechs: map[string]bool{"PLAIN": true}, AuthHandler: handler, LogRead: logSMTPRead, LogWrite: logSMTPWrite}
	}
	c := newSizeSMTPClient(t, newServer(authHandler))
	if code, _, _ := plainIdentityExchange(t, c, other, username, password, false); code != 535 {
		t.Fatal("different authorization identity was not rejected")
	}
	if code, _, _ := plainIdentityExchange(t, c, username, username, "private-synthetic-wrong", true); code != 535 {
		t.Fatal("wrong synthetic password was not rejected")
	}
	if code, _, _ := plainIdentityExchange(t, c, username, username, password, false); code != 235 {
		t.Fatal("matching authorization identity failed to authenticate")
	}
	c.command("QUIT", 221)
	c = newSizeSMTPClient(t, newServer(authHandlerAny))
	if code, _, _ := plainIdentityExchange(t, c, username, username, password, true); code != 235 {
		t.Fatal("accept-any SMTP authentication failed")
	}
	c.command("QUIT", 221)
	for _, value := range []string{username, password, other, "private-synthetic-wrong"} {
		if strings.Contains(output.String(), value) {
			t.Fatal("SMTP handler logs exposed authentication data")
		}
	}
}
