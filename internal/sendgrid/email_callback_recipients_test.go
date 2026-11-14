package sendgrid

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestEmailCallbacksDoNotRepeatCopiedRecipientsPerPersonalization(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldPolicy := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.ScopedEmailCallbackPolicyFile = oldDB, oldTenant, oldLocal, oldOpen, oldPolicy
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "email-callback.db"), "", false, true
	path := filepath.Join(t.TempDir(), "policy.json")
	policy := `{"targets":[{"environment_id":"` + storage.LegacyEnvironmentID + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
	if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
	setup()
	defer storage.Close()
	payload := `{"from":{"email":"sender@example.test"},"subject":"Synthetic","content":[{"type":"text/plain","value":"Body"}],"personalizations":[{"to":[{"email":"one@example.test"},{"email":"two@example.test"}],"cc":[{"email":"copy@example.test"}],"bcc":[{"email":"blind@example.test"}]}]}`
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(payload))
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("capture returned HTTP %d", w.Code)
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	rows, err := database.Query(`SELECT Recipient, COUNT(*) FROM email_callback_jobs GROUP BY Recipient`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]int{}
	for rows.Next() {
		var recipient string
		var count int
		if err := rows.Scan(&recipient, &count); err != nil {
			t.Fatal(err)
		}
		seen[recipient] = count
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"one@example.test", "two@example.test", "copy@example.test", "blind@example.test"} {
		if seen[address] != 1 {
			t.Errorf("recipient %s has %d event sequences, want one", address, seen[address])
		}
	}
	if len(seen) != 4 {
		t.Fatal("unexpected callback recipients")
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	query := `WITH RECURSIVE numbers(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM numbers WHERE n < 4090) INSERT INTO email_callback_jobs (ID, RecordID, EnvironmentID, CallbackURL, Recipient, KeyFingerprint, Events, DelayMS, NextAt) SELECT printf('synthetic-%d', n), 'synthetic', ?, 'http://127.0.0.1/events', 'synthetic@example.test', '', '[]', 0, 0 FROM numbers`
	if _, err := database.Exec(query, storage.LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(payload))
	r.RemoteAddr = "127.0.0.1:1234"
	w = httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("full callback queue returned HTTP %d, want 503", w.Code)
	}
	var captures int
	if err := database.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&captures); err != nil || captures != 2 {
		t.Fatal("full queue left a partial email batch")
	}
}
