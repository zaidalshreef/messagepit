package pop3

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func connectPOP3Plaintext(t *testing.T, addr string) *pop3TLSClient {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		t.Fatal("plaintext POP3 connection failed")
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
	greeting, err := c.read.ReadLine()
	if err != nil || !strings.HasPrefix(greeting, "+OK") {
		t.Fatal("POP3 greeting failed")
	}
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "+OK")
	return c
}

func TestPOP3QuitReportsDeletionFailure(t *testing.T) {
	for _, mode := range []string{"tls", "plaintext"} {
		t.Run(mode, func(t *testing.T) {
			certPath, keyPath, roots := pop3TLSCertificate(t)
			if mode == "plaintext" {
				certPath, keyPath = "", ""
			}
			addr, cmd := pop3TLSWorker(t, "standalone", certPath, keyPath)
			startPOP3Worker(t, addr, cmd)
			connect := func() *pop3TLSClient {
				if mode == "tls" {
					return connectPOP3TLS(t, addr, roots)
				}
				return connectPOP3Plaintext(t, addr)
			}
			interrupted := connect()
			interrupted.command(t, "DELE 1", "+OK")
			writer, ok := interrupted.conn.(interface{ CloseWrite() error })
			if !ok || writer.CloseWrite() != nil {
				t.Fatal("synthetic POP3 disconnect failed")
			}
			if _, err := interrupted.read.ReadLine(); !errors.Is(err, io.EOF) {
				t.Fatal("interrupted POP3 session did not close")
			}
			c := connect()
			c.command(t, "STAT", "+OK 4 ")
			_ = c.multiline(t, "RETR 1")
			var dbPath string
			for _, entry := range cmd.Env {
				if value, found := strings.CutPrefix(entry, "MIM_TEST_POP3_TLS_DB="); found {
					dbPath = value
				}
			}
			if dbPath == "" {
				t.Fatal("synthetic database path missing")
			}
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if _, err := db.Exec(`CREATE TRIGGER fail_pop3_update BEFORE DELETE ON mailbox BEGIN SELECT RAISE(ABORT, 'private-synthetic-storage-error'); END`); err != nil {
				t.Fatal("synthetic deletion failure could not be installed")
			}
			c.command(t, "DELE 1", "+OK")
			if _, err := fmt.Fprint(c.conn, "QUIT\r\n"); err != nil {
				t.Fatal("POP3 QUIT write failed")
			}
			reply, err := c.read.ReadLine()
			if err != nil || !strings.HasPrefix(reply, "-ERR") || strings.Contains(reply, "private-synthetic-storage-error") {
				t.Fatal("POP3 QUIT did not report the deletion failure safely")
			}
			if _, err := c.read.ReadLine(); !errors.Is(err, io.EOF) {
				t.Fatal("POP3 session remained open after failed update")
			}
			c = connect()
			c.command(t, "STAT", "+OK 4 ")
			_ = c.multiline(t, "RETR 1")
			if _, err := db.Exec(`DROP TRIGGER fail_pop3_update`); err != nil {
				t.Fatal("synthetic deletion failure could not be cleared")
			}
			c.command(t, "DELE 1", "+OK")
			c.command(t, "QUIT", "+OK")
			var remaining int
			if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&remaining); err != nil || remaining != 3 {
				t.Fatal("POP3 QUIT reported success before committing the deletion")
			}
			if _, err := c.read.ReadLine(); !errors.Is(err, io.EOF) {
				t.Fatal("POP3 update did not finish")
			}
			c = connect()
			c.command(t, "STAT", "+OK 3 ")
			c.command(t, "QUIT", "+OK")
		})
	}
}
