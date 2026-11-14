package sendgrid

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMailSendRejectsDuplicateRecipientsWithinPersonalization(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-recipient-key"
				f.secret = config.SendGridAPIKey
			}
			if mode != "open" {
				invalid := f
				invalid.secret = "synthetic-invalid-key"
				if response := invalid.request(validPayload(t, nil)); response.Code != http.StatusUnauthorized {
					t.Fatal("invalid credential was accepted")
				}
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				invalid := f
				invalid.secret = viewer
				if response := invalid.request(validPayload(t, nil)); response.Code != http.StatusUnauthorized {
					t.Fatal("viewer credential was accepted")
				}
			}
			for name, duplicate := range map[string]map[string]any{
				"to-to":        {"to": []map[string]string{{"email": "private@example.test"}, {"email": "PRIVATE@example.test"}}},
				"to-cc":        {"to": []map[string]string{{"email": "private@example.test"}}, "cc": []map[string]string{{"email": "private@example.test"}}},
				"to-bcc":       {"to": []map[string]string{{"email": "private@example.test"}}, "bcc": []map[string]string{{"email": "private@example.test"}}},
				"cc-cc":        {"to": []map[string]string{{"email": "other@example.test"}}, "cc": []map[string]string{{"email": "private@example.test"}, {"email": "PRIVATE@example.test"}}},
				"cc-bcc":       {"to": []map[string]string{{"email": "other@example.test"}}, "cc": []map[string]string{{"email": "private@example.test"}}, "bcc": []map[string]string{{"email": "private@example.test"}}},
				"bcc-bcc":      {"to": []map[string]string{{"email": "other@example.test"}}, "bcc": []map[string]string{{"email": "private@example.test"}, {"email": "private@example.test"}}},
				"display-name": {"to": []map[string]string{{"email": "Test <private@example.test>"}}, "cc": []map[string]string{{"email": "private@example.test", "name": "Another name"}}},
			} {
				for _, variant := range []string{"immediate", "scheduled", "validation"} {
					fields := map[string]any{"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "first@example.test"}}}, duplicate,
					}}
					if variant == "scheduled" {
						fields["send_at"] = time.Now().Add(time.Hour).Unix()
					} else if variant == "validation" {
						fields["mail_settings"] = map[string]any{"sandbox_mode": map[string]any{"enable": true}}
					}
					response := f.request(validPayload(t, fields))
					if response.Code != http.StatusBadRequest {
						t.Fatalf("%s %s duplicate returned %d", name, variant, response.Code)
					}
					assertJSONError(t, response)
					if strings.Contains(response.Body.String(), "private@example.test") || strings.Contains(response.Body.String(), "PRIVATE@example.test") {
						t.Fatal("duplicate recipient leaked in the response")
					}
					if len(f.messages(t)) != 0 {
						t.Fatal("invalid later personalization left a capture")
					}
					queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil || len(queued) != 0 {
						t.Fatal("duplicate recipient left scheduled work")
					}
				}
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("duplicate recipient work crossed environments")
				}
			}
			valid := validPayload(t, map[string]any{"personalizations": []map[string]any{
				{"to": []map[string]string{{"email": "same@example.test"}}, "subject": "First"},
				{"to": []map[string]string{{"email": "same@example.test"}}, "subject": "Second", "cc": []map[string]string{{"email": "copy@example.test"}}, "bcc": []map[string]string{{"email": "blind@example.test"}}},
			}})
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_recipient_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if response := f.request(valid); response.Code != http.StatusInternalServerError || len(f.messages(t)) != 0 {
				t.Fatal("storage failure did not preserve the empty inbox")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_recipient_capture`); err != nil {
				t.Fatal(err)
			}
			if response := f.request(valid); response.Code != http.StatusAccepted || len(f.messages(t)) != 2 {
				t.Fatal("valid separate personalizations did not recover")
			}
		})
	}
}
