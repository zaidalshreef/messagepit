package pop3

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestPOP3RqliteMaildropLimits(t *testing.T) {
	if os.Getenv("MIM_TEST_RQLITE_POP3_LIMITS") != "1" {
		t.Skip("requires an isolated loopback rqlite node")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
		t.Fatal("fixture must use its isolated loopback rqlite node")
	}
	certPath, keyPath, roots := pop3TLSCertificate(t)
	addr, worker := pop3TLSWorker(t, "standalone", certPath, keyPath)
	tenant := fmt.Sprintf("pop3limits_%d", time.Now().UnixNano())
	prefix := config.DBTenantID(tenant)
	worker.Env = append(worker.Env, "MIM_TEST_POP3_TLS_DB="+target.String(), "MIM_TEST_POP3_TLS_TENANT="+tenant)
	startPOP3Worker(t, addr, worker)
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var seed string
	if err := db.QueryRow(`SELECT ID FROM ` + prefix + `mailbox LIMIT 1`).Scan(&seed); err != nil {
		t.Fatal("synthetic source message missing")
	}
	sequence := `WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < 97) `
	if _, err := db.Exec(sequence+`INSERT INTO `+prefix+`mailbox (Created,ID,MessageID,Subject,Metadata,Size,Inline,Attachments,Read,SearchText,Snippet)
		SELECT m.Created, printf('pop3clone-%04d', seq.n), m.MessageID, m.Subject, m.Metadata, m.Size, m.Inline, m.Attachments, m.Read, m.SearchText, m.Snippet
		FROM `+prefix+`mailbox AS m CROSS JOIN seq WHERE m.ID = ?`, seed); err != nil {
		t.Fatal("synthetic mailbox summaries could not be seeded")
	}
	if _, err := db.Exec(sequence+`INSERT INTO `+prefix+`mailbox_data (ID,Email,Compressed)
		SELECT printf('pop3clone-%04d', seq.n), d.Email, d.Compressed FROM `+prefix+`mailbox_data AS d CROSS JOIN seq WHERE d.ID = ?`, seed); err != nil {
		t.Fatal("synthetic mailbox data could not be seeded")
	}
	c := openPOP3MaildropClient(t, "tls", addr, roots)
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "+OK")
	c.command(t, "STAT", "+OK 101 ")
	if entries := strings.Split(strings.TrimSpace(c.multiline(t, "UIDL")), "\n"); len(entries) != 101 || c.multiline(t, "RETR 101") == "" {
		t.Fatal("rqlite POP3 maildrop omitted a captured message")
	}
	c.command(t, "QUIT", "+OK")
	if _, err := db.Exec(`UPDATE `+prefix+`mailbox SET Size = ? WHERE ID = ?`, int64(128<<20)+1, seed); err != nil {
		t.Fatal("synthetic large summary could not be installed")
	}
	c = openPOP3MaildropClient(t, "tls", addr, roots)
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "-ERR maildrop exceeds login scan limit")
	c.command(t, "STAT", "-ERR")
	for _, table := range []string{"mailbox_data", "mailbox"} {
		if _, err := db.Exec(`DELETE FROM `+prefix+table+` WHERE ID = ?`, seed); err != nil {
			t.Fatal("synthetic mailbox could not be reduced")
		}
	}
	c.command(t, "PASS synthetic-password", "+OK")
	c.command(t, "STAT", "+OK 100 ")
	_ = c.multiline(t, "RETR 100")
	c.command(t, "QUIT", "+OK")
}
