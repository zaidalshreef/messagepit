package pop3

import (
	"bufio"
	"crypto/tls"
	"database/sql"
	"fmt"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestPOP3RejectsUnreadableMaildropAndRecovers(t *testing.T) {
	for _, mode := range []string{"plaintext", "tls"} {
		t.Run(mode, func(t *testing.T) {
			certPath, keyPath, roots := pop3TLSCertificate(t)
			if mode == "plaintext" {
				certPath, keyPath = "", ""
			}
			addr, worker := pop3TLSWorker(t, "standalone", certPath, keyPath)
			startPOP3Worker(t, addr, worker)
			var dbPath string
			for _, entry := range worker.Env {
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
			var id, metadata string
			if err := db.QueryRow(`SELECT ID, Metadata FROM mailbox LIMIT 1`).Scan(&id, &metadata); err != nil {
				t.Fatal("synthetic message not found")
			}
			if _, err := db.Exec(`UPDATE mailbox SET Metadata = ? WHERE ID = ?`, "private-synthetic-row-corruption", id); err != nil {
				t.Fatal("synthetic mailbox failure could not be installed")
			}

			var conn net.Conn
			if mode == "tls" {
				conn, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr,
					&tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
			} else {
				conn, err = net.DialTimeout("tcp4", addr, time.Second)
			}
			if err != nil {
				t.Fatal("POP3 connection failed")
			}
			t.Cleanup(func() { _ = conn.Close() })
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			c := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
			greeting, err := c.read.ReadLine()
			if err != nil || !strings.HasPrefix(greeting, "+OK") {
				t.Fatal("POP3 greeting failed")
			}
			c.command(t, "USER synthetic-user", "+OK")
			if _, err := fmt.Fprint(conn, "PASS synthetic-password\r\n"); err != nil {
				t.Fatal("POP3 password command failed")
			}
			response, err := c.read.ReadLine()
			if err != nil || !strings.HasPrefix(response, "-ERR") || strings.Contains(response, "private-synthetic-row-corruption") {
				t.Fatal("POP3 acknowledged or exposed the unreadable mailbox")
			}
			c.command(t, "STAT", "-ERR")
			if _, err := db.Exec(`UPDATE mailbox SET Metadata = ? WHERE ID = ?`, metadata, id); err != nil {
				t.Fatal("synthetic mailbox could not be restored")
			}
			c.command(t, "USER synthetic-user", "+OK")
			c.command(t, "PASS synthetic-password", "+OK")
			c.command(t, "STAT", "+OK 4 ")
			_ = c.multiline(t, "RETR 1")
			c.command(t, "QUIT", "+OK")
		})
	}
}
