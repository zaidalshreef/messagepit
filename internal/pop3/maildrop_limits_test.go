package pop3

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func pop3MaildropFixture(t *testing.T, mode string, extra int) (string, *x509.CertPool, *sql.DB) {
	t.Helper()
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
	if extra > 0 {
		var seed string
		if err := db.QueryRow(`SELECT ID FROM mailbox LIMIT 1`).Scan(&seed); err != nil {
			t.Fatal("synthetic source message missing")
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		sequence := `WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < ?) `
		if _, err := tx.Exec(sequence+`INSERT INTO mailbox (Created,ID,MessageID,Subject,Metadata,Size,Inline,Attachments,Read,SearchText,Snippet)
			SELECT m.Created, printf('pop3clone-%04d', seq.n), m.MessageID, m.Subject, m.Metadata, m.Size, m.Inline, m.Attachments, m.Read, m.SearchText, m.Snippet
			FROM mailbox AS m CROSS JOIN seq WHERE m.ID = ?`, extra, seed); err != nil {
			t.Fatal("synthetic mailbox summaries could not be seeded")
		}
		if _, err := tx.Exec(sequence+`INSERT INTO mailbox_data (ID,Email,Compressed)
			SELECT printf('pop3clone-%04d', seq.n), d.Email, d.Compressed FROM mailbox_data AS d CROSS JOIN seq WHERE d.ID = ?`, extra, seed); err != nil {
			t.Fatal("synthetic mailbox data could not be seeded")
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	return addr, roots, db
}

func openPOP3MaildropClient(t *testing.T, mode, addr string, roots *x509.CertPool) *pop3TLSClient {
	t.Helper()
	var conn net.Conn
	var err error
	if mode == "tls" {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr,
			&tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	} else {
		conn, err = net.DialTimeout("tcp4", addr, time.Second)
	}
	if err != nil {
		t.Fatal("POP3 fixture connection failed")
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
	if greeting, err := c.read.ReadLine(); err != nil || !strings.HasPrefix(greeting, "+OK") {
		t.Fatal("POP3 greeting failed")
	}
	return c
}

func TestPOP3MaildropBeyond100Messages(t *testing.T) {
	for _, mode := range []string{"plaintext", "tls"} {
		t.Run(mode, func(t *testing.T) {
			addr, roots, db := pop3MaildropFixture(t, mode, 97)
			c := openPOP3MaildropClient(t, mode, addr, roots)
			c.command(t, "USER synthetic-user", "+OK")
			c.command(t, "PASS synthetic-password", "+OK")
			c.command(t, "STAT", "+OK 101 ")
			entries := strings.Split(strings.TrimSpace(c.multiline(t, "UIDL")), "\n")
			seen := make(map[string]bool)
			for _, entry := range entries {
				fields := strings.Fields(entry)
				if len(fields) != 2 || seen[fields[1]] {
					t.Fatal("POP3 maildrop returned duplicate or malformed IDs")
				}
				seen[fields[1]] = true
			}
			if len(seen) != 101 || c.multiline(t, "RETR 101") == "" {
				t.Fatal("POP3 maildrop omitted a captured message")
			}
			c.command(t, "DELE 101", "+OK")
			c.command(t, "QUIT", "+OK")
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&count); err != nil || count != 100 {
				t.Fatal("POP3 deletion did not commit the selected message")
			}
		})
	}
}

func TestPOP3MaildropCountLimitAndRecovery(t *testing.T) {
	addr, roots, db := pop3MaildropFixture(t, "plaintext", 997)
	c := openPOP3MaildropClient(t, "plaintext", addr, roots)
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "-ERR maildrop exceeds 1000 messages")
	c.command(t, "STAT", "-ERR")
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&count); err != nil || count != 1001 {
		t.Fatal("maildrop limit changed captured messages")
	}
	for _, table := range []string{"mailbox_data", "mailbox"} {
		if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, table), "pop3clone-0001"); err != nil {
			t.Fatal("synthetic mailbox could not be reduced")
		}
	}
	c.command(t, "PASS synthetic-password", "+OK")
	c.command(t, "STAT", "+OK 1000 ")
	if entries := strings.Split(strings.TrimSpace(c.multiline(t, "UIDL")), "\n"); len(entries) != 1000 {
		t.Fatal("POP3 omitted messages at the supported limit")
	}
	if c.multiline(t, "RETR 1000") == "" {
		t.Fatal("POP3 could not retrieve the last supported message")
	}
	c.command(t, "QUIT", "+OK")
}

func TestPOP3MaildropScanLimitAndRecovery(t *testing.T) {
	addr, roots, db := pop3MaildropFixture(t, "tls", 0)
	var id string
	if err := db.QueryRow(`SELECT ID FROM mailbox LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Size = ? WHERE ID = ?`, int64(128<<20)+1, id); err != nil {
		t.Fatal("synthetic large summary could not be installed")
	}
	c := openPOP3MaildropClient(t, "tls", addr, roots)
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "-ERR maildrop exceeds login scan limit")
	c.command(t, "STAT", "-ERR")
	for _, table := range []string{"mailbox_data", "mailbox"} {
		if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, table), id); err != nil {
			t.Fatal("synthetic mailbox could not be reduced")
		}
	}
	c.command(t, "PASS synthetic-password", "+OK")
	c.command(t, "STAT", "+OK 3 ")
	_ = c.multiline(t, "RETR 1")
	c.command(t, "QUIT", "+OK")
}

func TestPOP3MaildropAggregateScanBudget(t *testing.T) {
	oldDB, oldTenant, oldCompression := config.Database, config.TenantID, config.Compression
	oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
	config.Database, config.TenantID, config.Compression = filepath.Join(t.TempDir(), "budget.db"), "", 1
	config.OpenWorkspace, config.LocalAuth = false, false
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.Compression = oldDB, oldTenant, oldCompression
		config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: budget\r\n\r\n" + strings.Repeat("synthetic data\n", 1024))
	ids := make([]string, 2)
	var stored int64
	for i := range ids {
		var err error
		ids[i], err = storage.Store(&body, nil)
		if err != nil {
			t.Fatal(err)
		}
		r, length, err := storage.OpenStandaloneEmailReader(context.Background(), ids[i])
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		if i == 0 {
			stored = length
		}
		if length != stored || length >= int64(len(body)) {
			t.Fatal("fixture does not use equally sized compressed captures")
		}
	}
	var expected wireSizeCounter
	_, _ = expected.Write(body)
	for _, tc := range []struct {
		name    string
		budget  pop3ScanBudget
		wantErr bool
	}{
		{"stored limit", pop3ScanBudget{stored: 2*stored - 1, decoded: 2 * int64(len(body))}, true},
		{"decoded limit", pop3ScanBudget{stored: 2 * stored, decoded: 2*int64(len(body)) - 1}, true},
		{"exact limits and recovery", pop3ScanBudget{stored: 2 * stored, decoded: 2 * int64(len(body))}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, id := range ids {
				size, err := getMessageWireSize(id, &tc.budget)
				if tc.wantErr && i == 1 {
					if !errors.Is(err, errPOP3ScanLimit) {
						t.Fatalf("aggregate scan limit was not enforced: %v", err)
					}
					return
				}
				if err != nil || size != expected.total() {
					t.Fatalf("valid compressed capture was not scanned correctly: %v", err)
				}
			}
		})
	}
}
