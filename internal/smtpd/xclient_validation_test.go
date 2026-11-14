package smtpd

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestXCLIENTTrustedValidationAndRecovery(t *testing.T) {
	// A panic in the connection goroutine terminates its process. Isolate the
	// regression so the original failure remains observable by the test runner.
	if os.Getenv("DEVLAB_XCLIENT_CHILD") != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestXCLIENTTrustedValidationAndRecovery$", "-test.count=1")
		child.Env = append(os.Environ(), "DEVLAB_XCLIENT_CHILD=1")
		output, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("trusted XCLIENT session failed: %v\n%s", err, output)
		}
		return
	}
	data := make(chan string, 2)
	srv := &Server{
		XClientAllowed: []string{"127.0.0.1"},
		Handler: func(_ net.Addr, _ string, _ []string, message []byte) error {
			data <- string(message)
			return nil
		},
	}
	client, _, _ := startTLSServer(t, srv)
	smtpReply(t, client, "EHLO proxy.example.test", 250)
	for _, command := range []string{"XCLIENT ADDR", "XCLIENT NAME", "XCLIENT", "XCLIENT ADDR=", "XCLIENT NAME=", "XCLIENT ADDR=not-an-ip", "XCLIENT ADDR=IPV6:192.0.2.1", "XCLIENT NAME=bad(host)", "XCLIENT NAME=bad\rhost"} {
		smtpReply(t, client, command, 501)
	}
	smtpReply(t, client, "XCLIENT ADDR=192.0.2.7 NAME=old.example.test", 250)
	for _, command := range []string{
		"XCLIENT ADDR=198.51.100.42 NAME", "XCLIENT ADDR=198.51.100.42 NAME=bad(host)",
		"XCLIENT ADDR=192.0.2.8 ADDR=198.51.100.42", "XCLIENT NAME=a.example NAME=b.example",
	} {
		smtpReply(t, client, command, 501)
	}
	capture := func() string {
		t.Helper()
		smtpReply(t, client, "MAIL FROM:<sender@example.test>", 250)
		smtpReply(t, client, "RCPT TO:<recipient@example.test>", 250)
		smtpReply(t, client, "DATA", 354)
		smtpReply(t, client, "Subject: synthetic\r\n\r\nBody\r\n.", 250)
		return <-data
	}
	first := capture()
	if !strings.Contains(first, "old.example.test [192.0.2.7]") || strings.Contains(first, "198.51.100.42") {
		t.Fatal("an invalid XCLIENT command changed the prior client identity")
	}
	smtpReply(t, client, "XCLIENT ADDR=IPV6:2001:db8::1 NAME=new.example.test", 250)
	second := capture()
	if !strings.Contains(second, "new.example.test [2001:db8::1]") || strings.Contains(second, "old.example.test") {
		t.Fatal("a corrected XCLIENT command did not replace the client identity")
	}
	smtpReply(t, client, "XCLIENT NAME=dev", 250)
	smtpReply(t, client, "XCLIENT aDdR=1.1.1.1 PROTO=ESMTP", 250)
	if message := capture(); !strings.Contains(message, "dev [1.1.1.1]") {
		t.Fatal("sequential proxy attributes or a short IPv4 address were not applied")
	}
	smtpReply(t, client, "XCLIENT NAME=[TEMPUNAVAIL]", 250)
	if message := capture(); !strings.Contains(message, "unknown [1.1.1.1]") {
		t.Fatal("unavailable proxy name retained the previous hostname")
	}
	smtpReply(t, client, "XCLIENT ADDR=[UNAVAILABLE]", 250)
	if message := capture(); !strings.Contains(message, "unknown [127.0.0.1]") {
		t.Fatal("unavailable proxy address retained the previous address")
	}
	smtpReply(t, client, "QUIT", 221)
}

func TestXCLIENTUntrustedClientCannotChangeIdentity(t *testing.T) {
	data := make(chan string, 1)
	srv := &Server{Handler: func(_ net.Addr, _ string, _ []string, message []byte) error {
		data <- string(message)
		return nil
	}}
	client, _, _ := startTLSServer(t, srv)
	smtpReply(t, client, "EHLO proxy.example.test", 250)
	// Preserve the existing ignored-response behavior for untrusted peers.
	smtpReply(t, client, "XCLIENT ADDR=192.0.2.7 NAME=spoof.example.test", 250)
	smtpReply(t, client, "XCLIENT ADDR", 250)
	smtpReply(t, client, "MAIL FROM:<sender@example.test>", 250)
	smtpReply(t, client, "RCPT TO:<recipient@example.test>", 250)
	smtpReply(t, client, "DATA", 354)
	smtpReply(t, client, "Subject: synthetic\r\n\r\nBody\r\n.", 250)
	if message := <-data; !strings.Contains(message, "[127.0.0.1]") || strings.Contains(message, "spoof.example.test") || strings.Contains(message, "192.0.2.7") {
		t.Fatal("untrusted XCLIENT changed the connection identity")
	}
	smtpReply(t, client, "QUIT", 221)
}
