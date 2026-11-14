package pop3

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestPOP3CommandLineLimitAndRecovery(t *testing.T) {
	for _, mode := range []string{"plaintext", "tls"} {
		t.Run(mode, func(t *testing.T) {
			certPath, keyPath, roots := pop3TLSCertificate(t)
			if mode == "plaintext" {
				certPath, keyPath = "", ""
			}
			addr, worker := pop3TLSWorker(t, "standalone", certPath, keyPath)
			startPOP3Worker(t, addr, worker)
			var conn net.Conn
			var err error
			if mode == "tls" {
				conn, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr,
					&tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
			} else {
				conn, err = net.DialTimeout("tcp4", addr, time.Second)
			}
			if err != nil {
				t.Fatal("POP3 connection failed")
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			c := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
			if greeting, err := c.read.ReadLine(); err != nil || !strings.HasPrefix(greeting, "+OK") {
				t.Fatal("POP3 greeting failed")
			}
			// USER + SP + 248 bytes + CRLF is exactly the advertised 255-octet limit.
			c.command(t, "USER "+strings.Repeat("a", 248), "+OK")
			if _, err := fmt.Fprintf(conn, "USER %s\r\nUSER synthetic-user\r\nPASS synthetic-password\r\n", strings.Repeat("b", 249)); err != nil {
				t.Fatal("pipelined POP3 commands could not be sent")
			}
			line, err := c.read.ReadLine()
			if err != nil || !strings.HasPrefix(line, "-ERR") || strings.Contains(line, strings.Repeat("b", 10)) {
				t.Error("256-octet command was accepted or echoed")
			}
			for i := 0; i < 2; i++ {
				line, err = c.read.ReadLine()
				if err != nil || !strings.HasPrefix(line, "+OK") {
					t.Fatal("pipelined authentication did not recover")
				}
			}
			c.command(t, "DELE 1", "+OK")
			// A large command that trims to QUIT must not commit the pending deletion.
			limitLine := "NOOP" + strings.Repeat(" ", maxPOP3DrainBytes-len("NOOP\r\n")) + "\r\n"
			if _, err := fmt.Fprintf(conn, "QUIT%s\r\nSTAT\r\nRSET\r\nNOOP\n%sNOOP\r\nQUIT\r\n", strings.Repeat(" ", 16384), limitLine); err != nil {
				t.Fatal("oversized POP3 command could not be sent")
			}
			line, err = c.read.ReadLine()
			if err != nil || !strings.HasPrefix(line, "-ERR") {
				t.Error("oversized QUIT was accepted")
				var retry *pop3TLSClient
				if mode == "tls" {
					retry = connectPOP3TLS(t, addr, roots)
				} else {
					retry = connectPOP3Plaintext(t, addr)
				}
				retry.command(t, "STAT", "+OK 4 ")
				retry.command(t, "QUIT", "+OK")
				return
			}
			for _, want := range []string{"+OK 3 ", "+OK", "+OK", "-ERR", "+OK", "+OK"} {
				line, err = c.read.ReadLine()
				if err != nil || !strings.HasPrefix(line, want) {
					t.Fatal("pipelined command or pending deletion state was lost")
				}
			}
			var retry *pop3TLSClient
			if mode == "tls" {
				retry = connectPOP3TLS(t, addr, roots)
			} else {
				retry = connectPOP3Plaintext(t, addr)
			}
			retry.command(t, "STAT", "+OK 4 ")
			retry.command(t, "QUIT", "+OK")
			if mode == "tls" {
				retry = connectPOP3TLS(t, addr, roots)
			} else {
				retry = connectPOP3Plaintext(t, addr)
			}
			retry.command(t, "DELE 1", "+OK")
			// The peer need not finish the oversized line before the server closes.
			if n, err := fmt.Fprintf(retry.conn, "QUIT%s", strings.Repeat(" ", maxPOP3DrainBytes-len("QUIT"))); err != nil || n != maxPOP3DrainBytes {
				t.Fatal("drain-limit test did not send the full unterminated input")
			}
			if _, err := retry.read.ReadLine(); err == nil {
				t.Fatal("drain-limit connection remained open")
			} else if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				t.Fatal("drain limit waited for the command deadline")
			}
			if mode == "tls" {
				retry = connectPOP3TLS(t, addr, roots)
			} else {
				retry = connectPOP3Plaintext(t, addr)
			}
			retry.command(t, "STAT", "+OK 4 ")
			retry.command(t, "QUIT", "+OK")
			if mode == "tls" {
				retry = connectPOP3TLS(t, addr, roots)
			} else {
				retry = connectPOP3Plaintext(t, addr)
			}
			retry.command(t, "DELE 1", "+OK")
			if _, err := fmt.Fprintf(retry.conn, "QUIT%s", strings.Repeat(" ", 8192)); err != nil {
				t.Fatal("incomplete oversized command could not be sent")
			}
			writer, ok := retry.conn.(interface{ CloseWrite() error })
			if !ok || writer.CloseWrite() != nil {
				t.Fatal("synthetic POP3 disconnect failed")
			}
			if _, err := retry.read.ReadLine(); !errors.Is(err, io.EOF) {
				t.Fatal("incomplete oversized command did not close cleanly")
			}
			if mode == "tls" {
				retry = connectPOP3TLS(t, addr, roots)
			} else {
				retry = connectPOP3Plaintext(t, addr)
			}
			retry.command(t, "STAT", "+OK 4 ")
			retry.command(t, "QUIT", "+OK")
		})
	}
}
