package pop3

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestPOP3InvalidArgumentsPreserveTransaction(t *testing.T) {
	for _, mode := range []string{"plaintext", "tls"} {
		t.Run(mode, func(t *testing.T) {
			certPath, keyPath, roots := pop3TLSCertificate(t)
			if mode == "plaintext" {
				certPath, keyPath = "", ""
			}
			addr, worker := pop3TLSWorker(t, "standalone", certPath, keyPath)
			startPOP3Worker(t, addr, worker)
			connect := func() *pop3TLSClient {
				if mode == "tls" {
					return connectPOP3TLS(t, addr, roots)
				}
				return connectPOP3Plaintext(t, addr)
			}
			c := connect()
			reject := func(command string) bool {
				t.Helper()
				if _, err := fmt.Fprintf(c.conn, "%s\r\n", command); err != nil {
					t.Fatal("POP3 command write failed")
				}
				line, err := c.read.ReadLine()
				if err != nil {
					t.Fatal("POP3 response read failed")
				}
				if !strings.HasPrefix(line, "-ERR") {
					t.Errorf("%s accepted surplus arguments", command)
					if strings.HasPrefix(command, "CAPA ") && strings.HasPrefix(line, "+OK") {
						if _, err := io.ReadAll(c.read.DotReader()); err != nil {
							t.Fatal("unexpected CAPA response could not be drained")
						}
					}
					return false
				}
				return true
			}

			for _, command := range []string{"CAPA extra", "STAT extra", "NOOP extra", "LIST 1 extra", "DELE", "DELE 1 extra"} {
				reject(command)
				c.command(t, "NOOP", "+OK")
			}
			capabilities := c.multiline(t, "CAPA")
			for _, capability := range []string{"TOP\n", "USER\n", "UIDL\n"} {
				if !strings.Contains(capabilities, capability) {
					t.Fatal("CAPA did not recover after malformed arguments")
				}
			}
			if lines := strings.Split(strings.TrimSpace(c.multiline(t, "LIST")), "\n"); len(lines) != 4 {
				t.Fatal("malformed DELE changed the maildrop")
			}
			c.command(t, "nOoP  ", "+OK")
			c.command(t, "LiSt 1", "+OK 1 ")
			c.command(t, "RSET", "+OK")
			c.command(t, "DELE 1", "+OK")
			reject("RSET extra")
			if _, err := fmt.Fprint(c.conn, "STAT\r\n"); err != nil {
				t.Fatal(err)
			}
			status, err := c.read.ReadLine()
			if err != nil || !strings.HasPrefix(status, "+OK 3 ") {
				t.Error("malformed RSET changed pending deletion marks")
			}
			c.command(t, "RSET", "+OK")
			c.command(t, "DELE 1", "+OK")
			if !reject("QUIT extra") {
				c = connect()
				if _, err := fmt.Fprint(c.conn, "STAT\r\n"); err != nil {
					t.Fatal(err)
				}
				status, err := c.read.ReadLine()
				if err != nil || !strings.HasPrefix(status, "+OK 4 ") {
					t.Error("malformed QUIT committed pending deletion")
				}
				c.command(t, "QUIT", "+OK")
				return
			}
			c.command(t, "STAT", "+OK 3 ")
			c.command(t, "RSET", "+OK")
			c.command(t, "STAT", "+OK 4 ")
			_ = c.multiline(t, "RETR 1")
			c.command(t, "DELE 2", "+OK")
			c.command(t, "QUIT", "+OK")
			c = connect()
			c.command(t, "STAT", "+OK 3 ")
			c.command(t, "QUIT", "+OK")
		})
	}
}

func TestPOP3InvalidQuitBeforeAuthentication(t *testing.T) {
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
			c.command(t, "CAPA extra", "-ERR")
			_ = c.multiline(t, "CAPA")
			c.command(t, "STAT extra", "-ERR user not authenticated")
			c.command(t, "QUIT extra", "-ERR")
			c.command(t, "USER synthetic-user", "+OK")
			c.command(t, "PASS synthetic-password", "+OK")
			c.command(t, "STAT", "+OK 4 ")
			c.command(t, "QUIT", "+OK")
		})
	}
}
