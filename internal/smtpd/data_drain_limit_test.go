package smtpd

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSMTPOversizeDataDrainClosesUnterminatedUpload(t *testing.T) {
	var called atomic.Bool
	srv := &Server{MaxSize: 32, Timeout: 2 * time.Second, Handler: func(net.Addr, string, []string, []byte) error {
		called.Store(true)
		return nil
	}}
	c := newRecoveryClient(t, srv, nil)
	c.command("HELO synthetic.example", "250")
	c.command("MAIL FROM:<sender@example.test>", "250")
	c.command("RCPT TO:<recipient@example.test>", "250")
	c.command("DATA", "354")
	if err := c.conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	written := make(chan struct{})
	go func() {
		_, _ = io.WriteString(c.conn, strings.Repeat("x", 2<<20)) // No DATA terminator.
		close(written)
	}()
	c.response("552")
	if _, err := c.reader.ReadString('\n'); err == nil {
		t.Fatal("SMTP connection remained usable after exceeding the drain limit")
	}
	<-written
	if called.Load() {
		t.Fatal("unterminated oversized upload reached the message handler")
	}
}

func TestSMTPOversizeDataDrainOverTCP(t *testing.T) {
	var called atomic.Bool
	srv := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 32, Timeout: 2 * time.Second,
		Handler: func(net.Addr, string, []string, []byte) error {
			called.Store(true)
			return nil
		}}
	c := newSizeSMTPClient(t, srv)
	c.command("MAIL FROM:<sender@example.test>", 250)
	c.command("RCPT TO:<recipient@example.test>", 250)
	c.command("DATA", 354)
	written := make(chan struct{})
	go func() {
		_, _ = c.conn.W.WriteString(strings.Repeat("x", 2<<20))
		_ = c.conn.W.Flush()
		close(written)
	}()
	if _, _, err := c.conn.ReadResponse(552); err != nil {
		t.Fatalf("oversized TCP upload was not rejected: %v", err)
	}
	if _, _, err := c.conn.ReadResponse(0); err == nil {
		t.Fatal("TCP connection remained usable after the drain limit")
	}
	<-written
	if called.Load() {
		t.Fatal("oversized TCP upload reached the message handler")
	}
}

func TestSMTPOversizeDrainClosesWhenClientDoesNotRead(t *testing.T) {
	srv := &Server{MaxSize: 32, Timeout: 10 * time.Second, Handler: func(net.Addr, string, []string, []byte) error {
		return nil
	}}
	c := newRecoveryClient(t, srv, nil)
	c.command("HELO synthetic.example", "250")
	c.command("MAIL FROM:<sender@example.test>", "250")
	c.command("RCPT TO:<recipient@example.test>", "250")
	c.command("DATA", "354")
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(c.conn, strings.Repeat("x", 2<<20))
		written <- err
	}()
	select {
	case err := <-written:
		if err == nil {
			t.Fatal("oversized upload completed while the client ignored the rejection")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client not reading the rejection kept the session open")
	}
}

func TestSMTPOversizeDrainDeadlineIsNotExtendedByTraffic(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	s := &session{srv: &Server{MaxSize: 4, Timeout: time.Second}, conn: server, br: bufio.NewReader(server)}
	result := make(chan error, 1)
	go func() {
		_, err := s.readDataWithDrainLimit(1024, 100*time.Millisecond)
		result <- err
		_ = server.Close()
	}()
	written := make(chan struct{})
	go func() {
		defer close(written)
		if _, err := io.WriteString(client, "oversized\r\n"); err != nil {
			return
		}
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			if _, err := io.WriteString(client, "x\n"); err != nil {
				return
			}
		}
	}()
	select {
	case err := <-result:
		if !errors.Is(err, errDataDrainLimit) {
			t.Fatalf("continuous oversized upload returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("continuous traffic extended the oversized upload deadline")
	}
	_ = client.Close()
	<-written
}

func TestSMTPOversizeDrainByteBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want error
	}{
		{"at limit", "abcdefghij\r\n", maxSizeExceeded(4)},
		{"over limit", "abcdefghijk\r\n", errDataDrainLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := bufio.NewReaderSize(strings.NewReader(tc.body+".\r\nNOOP\r\n"), 16)
			s := &session{srv: &Server{MaxSize: 4}, br: reader}
			if _, err := s.readDataWithDrainLimit(8, time.Second); !errors.Is(err, tc.want) {
				t.Fatalf("drain returned %v, want %v", err, tc.want)
			}
			if tc.name == "at limit" {
				line, err := reader.ReadString('\n')
				if err != nil || line != "NOOP\r\n" {
					t.Fatalf("completed drain lost the next command: %q, %v", line, err)
				}
			}
		})
	}
}

func TestSMTPOversizeDrainRestoresUnlimitedReadTimeout(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	s := &session{srv: &Server{MaxSize: 4}, conn: server, br: bufio.NewReader(server)}
	written := make(chan struct{})
	go func() {
		defer close(written)
		_, _ = io.WriteString(client, "oversized\r\n.\r\n")
		time.Sleep(100 * time.Millisecond)
		_, _ = io.WriteString(client, "NOOP\r\n")
	}()
	if _, err := s.readDataWithDrainLimit(1024, 40*time.Millisecond); err != maxSizeExceeded(4) {
		t.Fatalf("completed oversized upload returned %v", err)
	}
	line, err := s.br.ReadString('\n')
	if err != nil || line != "NOOP\r\n" {
		t.Fatalf("completed drain left a read deadline: %q, %v", line, err)
	}
	<-written
}
