package mailgun

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailCallbacksRespectMultipartRecipients(t *testing.T) {
	for _, variant := range []string{"personalized", "mime-envelope"} {
		t.Run(variant, func(t *testing.T) {
			h := newTemplateHarness(t, "open")
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			path := filepath.Join(t.TempDir(), "policy.json")
			policy := `{"targets":[{"environment_id":"` + h.env + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
			if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
				t.Fatal(err)
			}
			config.ScopedEmailCallbackPolicyFile = path
			if variant == "personalized" {
				fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test,two@example.test"), textField("cc", "copy@example.test"), textField("bcc", "blind@example.test"), textField("subject", "Synthetic"), textField("text", "Body"), textField("recipient-variables", `{"one@example.test":{},"two@example.test":{}}`)}
				if response := h.request(fields, h.env, ""); response.Code != http.StatusOK {
					t.Fatalf("capture returned %d", response.Code)
				}
			} else {
				fields := []testField{textField("to", "one@example.test,blind@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: one@example.test,header-only@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
				if response := requestPersonalizedMIME(t, h, fields, h.env, ""); response.Code != http.StatusOK {
					t.Fatalf("MIME capture returned %d", response.Code)
				}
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
			wanted := []string{"one@example.test", "blind@example.test"}
			if variant == "personalized" {
				wanted = append(wanted, "two@example.test", "copy@example.test")
			}
			for _, recipient := range wanted {
				if seen[recipient] != 1 {
					t.Errorf("recipient %s has %d event sequences, want one", recipient, seen[recipient])
				}
			}
			if len(seen) != len(wanted) || seen["header-only@example.test"] != 0 {
				t.Fatal("unexpected callback recipients")
			}
		})
	}
}
