package smtpd

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSMTPFixtureWaitsForSession(t *testing.T) {
	previousDebug := Debug
	Debug = true
	defer func() { Debug = previousDebug }()
	blocked := make(chan struct{})
	resume := make(chan struct{})
	bodyDone := make(chan struct{})
	finished := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(resume) }) }
	defer release()
	server := &Server{Hostname: "localhost", DisableReverseDNS: true,
		LogRead: func(_, _, _ string) {},
		LogWrite: func(_, _, line string) {
			if strings.HasPrefix(line, "221 ") {
				close(blocked)
				<-resume
			}
		},
	}
	go func() {
		t.Run("client", func(t *testing.T) {
			c := newSizeSMTPClient(t, server)
			c.command("QUIT", 221)
			close(bodyDone)
		})
		close(finished)
	}()
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP session did not reach the final reply")
	}
	select {
	case <-bodyDone:
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP client did not receive the final reply")
	}
	select {
	case <-finished:
		t.Error("fixture returned before its SMTP session stopped")
	case <-time.After(25 * time.Millisecond):
	}
	release()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP fixture did not finish after its session resumed")
	}
}
