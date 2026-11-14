package smtpd

import (
	"database/sql"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailCallbacksUseSMTPEnvelopeRecipients(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	path := filepath.Join(t.TempDir(), "policy.json")
	policy := `{"targets":[{"environment_id":"` + fixture.environment + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
	if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
	body := []byte("From: sender@example.test\r\nTo: actual@example.test, header-only@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"actual@example.test", "blind@example.test"}, body, nil, fixture.environment, nil); err != nil {
		t.Fatal(err)
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	rows, err := database.Query(`SELECT Recipient FROM email_callback_jobs`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var recipient string
		if err := rows.Scan(&recipient); err != nil {
			t.Fatal(err)
		}
		seen[recipient] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || !seen["actual@example.test"] || !seen["blind@example.test"] || seen["header-only@example.test"] {
		t.Fatal("callbacks did not follow the SMTP envelope")
	}
}
