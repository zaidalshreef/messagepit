package config

import (
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/auth"
)

func TestLocalAuthRejectsConflictingAuthentication(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T)
	}{
		{"UI credentials", func(t *testing.T) {
			if err := auth.SetUIAuth("user:password"); err != nil {
				t.Fatal(err)
			}
		}},
		{"send API credentials", func(t *testing.T) {
			if err := auth.SetSendAPIAuth("user:password"); err != nil {
				t.Fatal(err)
			}
		}},
		{"send API accepts any credentials", func(*testing.T) { SendAPIAuthAcceptAny = true }},
		{"SMTP credentials", func(t *testing.T) {
			SMTPAuthAllowInsecure = true
			if err := auth.SetSMTPAuth("user:password"); err != nil {
				t.Fatal(err)
			}
		}},
		{"SMTP accepts any credentials", func(*testing.T) { SMTPAuthAllowInsecure = true; SMTPAuthAcceptAny = true }},
		{"POP3 credentials", func(t *testing.T) {
			if err := auth.SetPOP3Auth("user:password"); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetAuthentication(t)
			previousLocal, previousURL := LocalAuth, LocalPublicURL
			t.Cleanup(func() { LocalAuth, LocalPublicURL = previousLocal, previousURL })
			LocalAuth, LocalPublicURL = true, "http://127.0.0.1:8025"
			tt.setup(t)
			if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
				t.Fatalf("conflicting authentication was accepted: %v", err)
			}
		})
	}
}

func TestLocalAuthRejectsNonTransactionalRqlite(t *testing.T) {
	resetAuthentication(t)
	previousLocal, previousURL, previousDatabase := LocalAuth, LocalPublicURL, Database
	t.Cleanup(func() { LocalAuth, LocalPublicURL, Database = previousLocal, previousURL, previousDatabase })
	LocalAuth, LocalPublicURL = true, "http://127.0.0.1:8025"
	Database = "https://rqlite.example:4001"
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "requires SQLite") {
		t.Fatalf("shared mode accepted non-transactional rqlite: %v", err)
	}
	LocalAuth = false
	if err := VerifySharedDatabase(); err != nil {
		t.Fatalf("standalone rqlite was rejected: %v", err)
	}
}
