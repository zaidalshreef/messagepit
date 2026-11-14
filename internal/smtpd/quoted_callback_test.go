package smtpd

import (
	"database/sql"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestQuotedCallbackEnvelope(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMTPScheduleFixture(t, mode)
			old := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = old })
			policy := filepath.Join(t.TempDir(), "policy.json")
			data := `{"targets":[{"environment_id":"` + f.environment + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
			if err := os.WriteFile(policy, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			config.ScopedEmailCallbackPolicyFile = policy
			body := []byte("From: sender@example.test\r\nTo: \"User@tag\"@example.test\r\nSubject: Synthetic\r\n\r\nBody")
			if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{`"User@tag"@example.test`}, body, nil, f.environment, f.token); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient = ?`, `"User@tag"@example.test`).Scan(&count); err != nil || count != 1 {
				t.Fatalf("jobs=%d err=%v", count, err)
			}
		})
	}
}
