package smtpd

import (
	"bytes"
	"context"
	"database/sql"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPExpandedMailboxIdentity(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			config.ScopedEmailCallbackPolicyFile = ""
			if mode != "standalone" {
				path := filepath.Join(t.TempDir(), "policy.json")
				policy := `{"targets":[{"environment_id":"` + fixture.environment + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
				if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
					t.Fatal(err)
				}
				config.ScopedEmailCallbackPolicyFile = path
			}
			addresses := []string{"User@EXAMPLE.test", "user@example.test", "Σ@example.test", "σ@example.test", `"Name@tag"@example.test`}
			names := []string{"Upper", "Lower", "Greek upper", "Greek lower", "Quoted"}
			header := smtpAPIHeader(t, map[string]any{"to": addresses, "sub": map[string][]string{"-name-": names}})
			if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
				t.Fatalf("case-distinct personalized recipients were rejected: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != len(addresses) {
				t.Fatalf("got %d captures; want %d", len(items), len(addresses))
			}
			want := map[string]string{"User@EXAMPLE.test": "Upper", "user@example.test": "Lower", "Σ@example.test": "Greek upper", "σ@example.test": "Greek lower", "Name@tag@example.test": "Quoted"}
			seen := map[string]bool{}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("personalized message recipient missing")
				}
				address := message.To[0].Address
				name, ok := want[address]
				if !ok || seen[address] || !strings.Contains(message.Text, "Hello "+name) {
					t.Errorf("incorrect personalized recipient %q", address)
				}
				seen[address] = true
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte("placeholder@example.test")) || bytes.Contains(raw, []byte(`"sub"`)) {
					t.Error("personalized capture exposed routing or substitution data")
				}
				for _, value := range addresses {
					other, err := mail.ParseAddress(value)
					if err != nil {
						t.Fatal(err)
					}
					if other.Address != address && bytes.Contains(raw, []byte(value)) {
						t.Errorf("personalized capture exposed another recipient %q", other.Address)
					}
				}
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("personalized capture crossed environments")
			}
			if mode != "standalone" {
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				rows, err := db.Query(`SELECT Recipient FROM email_callback_jobs`)
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				callbacks := map[string]bool{}
				count := 0
				for rows.Next() {
					count++
					var value string
					if err := rows.Scan(&value); err != nil {
						t.Fatal(err)
					}
					address, err := mail.ParseAddress(value)
					if err != nil {
						t.Fatal("callback recipient was not a valid addr-spec")
					}
					callbacks[address.Address] = true
				}
				if err := rows.Err(); err != nil || len(callbacks) != len(want) || count != len(want) {
					t.Fatalf("callback recipients incomplete: %v", err)
				}
				for address := range want {
					if !callbacks[address] {
						t.Errorf("callback recipient %q missing", address)
					}
				}
			}
		})
	}
}

func TestSMTPExpandedCopyIdentityAndScheduling(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	routing := smtpAPIHeader(t, map[string]any{"to": []string{"User@example.test"}})
	if _, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, "Cc: User@EXAMPLE.test\r\n"+routing); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatal("matching private Cc was accepted")
	}
	id, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, "Cc: user@example.test\r\n"+routing)
	if err != nil {
		t.Fatalf("case-distinct visible copy was rejected: %v", err)
	}
	message, err := storage.ReadMessage(id)
	if err != nil || len(message.Cc) != 1 || message.Cc[0].Address != "user@example.test" {
		t.Fatal("case-distinct visible copy was lost")
	}
	id, err = sendSMTPAPI(t, fixture, []string{"placeholder@example.test"},
		"Bcc: user@example.test, User@EXAMPLE.test, Blind@example.test, blind@example.test, blind@EXAMPLE.test\r\n"+routing)
	if err != nil {
		t.Fatal(err)
	}
	message, err = storage.ReadMessage(id)
	if err != nil {
		t.Fatal(err)
	}
	var bcc []string
	for _, address := range message.Bcc {
		bcc = append(bcc, address.Address)
	}
	if want := []string{"user@example.test", "Blind@example.test", "blind@example.test"}; !slices.Equal(bcc, want) {
		t.Errorf("blind recipients = %q; want %q", bcc, want)
	}
	raw, err := storage.GetMessageRaw(id)
	if err != nil || bytes.Contains(bytes.ToLower(raw), []byte("bcc:")) || bytes.Contains(raw, []byte("blind@example.test")) {
		t.Error("private blind recipients appeared in raw MIME")
	}
	duplicate := smtpAPIHeader(t, map[string]any{"to": []string{"User@example.test", "User@EXAMPLE.test"}})
	if _, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, duplicate); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatal("same mailbox with domain-case variation was not rejected")
	}
	now := time.Now()
	scheduled := smtpAPIHeader(t, map[string]any{"to": []string{"User@example.test", "user@example.test"}, "send_each_at": []int64{now.Add(-time.Minute).Unix(), now.Add(time.Hour).Unix()}})
	if _, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, scheduled); err != nil {
		t.Fatalf("case-distinct schedule failed: %v", err)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
	if err != nil || len(queued) != 1 || queued[0].Count != 1 || queued[0].Due.Unix() != now.Add(time.Hour).Unix() {
		t.Fatal("case-distinct scheduled recipient was lost")
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 3 || len(smtpAPIMessages(t, fixture.other)) != 0 {
		t.Fatal("rejected, scheduled or cross-environment captures were incorrect")
	}
}

func TestSMTPRecipientVariablesMailboxIdentity(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			header := "X-Mailgun-Recipient-Variables: {\"User@example.test\":{\"name\":\"Upper\",\"id\":1},\"user@example.test\":{\"name\":\"Lower\",\"id\":2}}\r\n"
			if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"User@example.test", "user@example.test"}); err != nil {
				t.Fatalf("case-distinct recipient variables were rejected: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("got %d personalized captures", len(items))
			}
			want := map[string]string{"User@example.test": "Upper", "user@example.test": "Lower"}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || !strings.Contains(message.Text, "Hello "+want[message.To[0].Address]) || want[message.To[0].Address] == "" {
					t.Fatal("recipient variables did not follow case-distinct addresses")
				}
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("recipient-variable capture crossed environments")
			}
		})
	}
}
