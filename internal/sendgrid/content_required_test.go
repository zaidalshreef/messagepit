package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMailSendRequiresContentWithoutTemplate(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-local-key"
				f.secret = config.SendGridAPIKey
			}
			base := func() map[string]any {
				return map[string]any{
					"from": map[string]string{"email": "sender@example.test"}, "subject": "Synthetic",
					"personalizations": []map[string]any{{"to": []map[string]string{{"email": "one@example.test"}}}, {"to": []map[string]string{{"email": "two@example.test"}}}},
				}
			}
			encode := func(fields map[string]any) string {
				t.Helper()
				body, err := json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
				return string(body)
			}
			assertEmpty := func() {
				t.Helper()
				if count := storage.CountTotal(); count != 0 {
					t.Fatalf("rejected request stored %d messages", count)
				}
				queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
				if err != nil || len(queued) != 0 {
					t.Fatal("rejected request left scheduled work")
				}
			}
			if mode != "open" {
				unauthorized := f
				unauthorized.secret = "synthetic-invalid-key"
				if response := unauthorized.request(encode(base())); response.Code != http.StatusUnauthorized {
					t.Fatalf("invalid credential returned %d", response.Code)
				}
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized := f
				unauthorized.secret = viewer
				if response := unauthorized.request(encode(base())); response.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", response.Code)
				}
			}
			for _, content := range []string{"omitted", "null", "empty", "attachment-only"} {
				for _, scheduled := range []bool{false, true} {
					for _, validationOnly := range []bool{false, true} {
						fields := base()
						switch content {
						case "null":
							fields["content"] = nil
						case "empty":
							fields["content"] = []any{}
						case "attachment-only":
							fields["attachments"] = []map[string]string{{"filename": "synthetic.txt", "content": "c3ludGhldGlj"}}
						}
						if scheduled {
							fields["send_at"] = time.Now().Add(time.Hour).Unix()
						}
						if validationOnly {
							fields["mail_settings"] = map[string]any{"sandbox_mode": map[string]any{"enable": true}}
						}
						response := f.request(encode(fields))
						if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "content") {
							t.Fatalf("%s scheduled=%t validation=%t returned %d", content, scheduled, validationOnly, response.Code)
						}
						assertJSONError(t, response)
						assertEmpty()
					}
				}
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("rejected request crossed environments")
				}
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_required_content_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			valid := validPayload(t, nil)
			if response := f.request(valid); response.Code != http.StatusInternalServerError {
				t.Fatalf("injected storage failure returned %d", response.Code)
			}
			assertEmpty()
			if _, err := db.Exec(`DROP TRIGGER reject_required_content_capture`); err != nil {
				t.Fatal(err)
			}
			if response := f.request(valid); response.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
				t.Fatal("valid request did not recover after storage failure")
			}
			message, err := storage.GetMessage(f.messages(t)[0].ID)
			if err != nil || !strings.Contains(message.Text, "Hello") {
				t.Fatal("valid request lost its content")
			}
		})
	}
}
