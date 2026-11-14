package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func identityPolicy(t *testing.T, f scheduledJSONFixture) {
	t.Helper()
	old := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = old })
	config.ScopedEmailCallbackPolicyFile = ""
	if f.mode == "standalone" {
		return
	}
	path := filepath.Join(t.TempDir(), "callbacks.json")
	policy := fmt.Sprintf(`{"targets":[{"environment_id":%q,"url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`, f.environment)
	if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
}

func TestSendGridDistinctRecipientIdentity(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			identityPolicy(t, f)
			p := map[string]any{"to": []map[string]string{{"email": "User@example.test"}, {"email": "user@example.test"}}, "cc": []map[string]string{{"email": "userσ@example.test"}}, "bcc": []map[string]string{{"email": "userς@example.test"}}}
			body := validPayload(t, map[string]any{"personalizations": []map[string]any{p}})
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				denied := f
				denied.secret = viewer
				if w := denied.request(body); w.Code != http.StatusUnauthorized || len(f.messages(t)) != 0 {
					t.Fatal("viewer was allowed to capture")
				}
			}
			if w := f.request(body); w.Code != http.StatusAccepted {
				t.Fatalf("distinct recipients returned %d: %s", w.Code, w.Body.String())
			}
			items := f.messages(t)
			if len(items) != 2 {
				t.Fatalf("captures=%d", len(items))
			}
			for _, item := range items {
				msg, err := storage.ReadMessage(item.ID)
				if err != nil || len(msg.To) != 1 || len(msg.Cc) != 1 || msg.Cc[0].Address != "userσ@example.test" || len(msg.Bcc) != 1 || msg.Bcc[0].Address != "userς@example.test" {
					t.Fatalf("recipient metadata lost: %v", err)
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || strings.Contains(strings.ToLower(string(raw)), "bcc:") || strings.Contains(string(raw), "userς@example.test") {
					t.Fatal("blind recipient appeared in raw MIME")
				}
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("capture crossed environment")
				}
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient IN (?, ?, ?, ?)`, "User@example.test", "user@example.test", "userσ@example.test", "userς@example.test").Scan(&count); err != nil || count != 4 {
					t.Fatalf("recipient callbacks=%d err=%v", count, err)
				}
			}
		})
	}
}

func TestSendGridDistinctReplyIdentity(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, kind := range []string{"direct", "substituted"} {
			t.Run(mode+"/"+kind, func(t *testing.T) {
				f := newScheduledJSONFixture(t, mode)
				identityPolicy(t, f)
				fields := map[string]any{"reply_to_list": []map[string]string{{"email": "User@example.test"}, {"email": "user@example.test"}, {"email": "userσ@example.test"}, {"email": "userς@example.test"}}}
				if kind == "substituted" {
					fields = map[string]any{"reply_to_list": []map[string]string{{"email": "user-a-@example.test"}, {"email": "user-b-@example.test"}}, "personalizations": []map[string]any{{"to": []map[string]string{{"email": "recipient@example.test"}}, "substitutions": map[string]string{"-a-": "σ", "-b-": "ς"}}}}
				}
				if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
					t.Fatalf("distinct replies returned %d: %s", w.Code, w.Body.String())
				}
				items := f.messages(t)
				if len(items) != 1 {
					t.Fatalf("captures=%d", len(items))
				}
				msg, err := storage.ReadMessage(items[0].ID)
				if err != nil {
					t.Fatal(err)
				}
				want := 4
				if kind == "substituted" {
					want = 2
				}
				if len(msg.ReplyTo) != want {
					t.Fatalf("reply count=%d", len(msg.ReplyTo))
				}
			})
		}
	}
}

func TestSendGridDistinctGlobalBCCIdentity(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, kind := range []string{"unicode", "quoted"} {
			t.Run(mode+"/"+kind, func(t *testing.T) {
				f := newScheduledJSONFixture(t, mode)
				identityPolicy(t, f)
				to, bcc := "userσ@example.test", "userς@example.test"
				if kind == "quoted" {
					to = `"User@tag"@example.test`
					bcc = `"user@tag"@example.test`
				}
				personalizations := []map[string]any{{"to": []map[string]string{{"email": to}}}}
				setting := map[string]any{"enable": true, "email": bcc}
				validation := map[string]any{"personalizations": personalizations, "mail_settings": map[string]any{"bcc": setting, "sandbox_mode": map[string]any{"enable": true}}}
				if w := f.request(validPayload(t, validation)); w.Code != http.StatusOK || len(f.messages(t)) != 0 {
					t.Fatalf("validation-only returned %d or captured a message", w.Code)
				}
				fields := map[string]any{"personalizations": personalizations, "mail_settings": map[string]any{"bcc": setting}}
				if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
					t.Fatalf("distinct global Bcc returned %d: %s", w.Code, w.Body.String())
				}
				items := f.messages(t)
				if len(items) != 1 {
					t.Fatalf("captures=%d", len(items))
				}
				msg, err := storage.ReadMessage(items[0].ID)
				wantBCC := bcc
				if kind == "quoted" {
					wantBCC = "user@tag@example.test"
				}
				if err != nil || len(msg.Bcc) != 1 || msg.Bcc[0].Address != wantBCC {
					t.Fatalf("Bcc metadata lost: %v", err)
				}
				if mode != "standalone" {
					db, err := sql.Open("sqlite", config.Database)
					if err != nil {
						t.Fatal(err)
					}
					defer db.Close()
					var count int
					if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient IN (?, ?)`, to, bcc).Scan(&count); err != nil || count != 2 {
						t.Fatalf("global Bcc callback recipients = %d, %v", count, err)
					}
				}
				raw, err := storage.GetMessageRaw(items[0].ID)
				if err != nil || strings.Contains(strings.ToLower(string(raw)), "bcc:") {
					t.Fatal("raw MIME exposed Bcc")
				}
			})
		}
	}
}

func TestSendGridMailboxIdentityScheduleAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			identityPolicy(t, f)
			due := time.Now().Add(time.Hour).Unix()
			fields := map[string]any{
				"send_at":          due,
				"personalizations": []map[string]any{{"to": []map[string]string{{"email": "User@example.test"}}, "cc": []map[string]string{{"email": "user@example.test"}}}},
				"mail_settings":    map[string]any{"bcc": map[string]any{"enable": true, "email": `"user@tag"@example.test`}},
			}
			invalid := map[string]any{
				"send_at":          due,
				"personalizations": []map[string]any{{"to": []map[string]string{{"email": "User@example.test"}}}},
				"mail_settings":    map[string]any{"bcc": map[string]any{"enable": true, "email": "User@EXAMPLE.test"}},
			}
			if w := f.request(validPayload(t, invalid)); w.Code != http.StatusBadRequest {
				t.Fatalf("duplicate setting returned %d", w.Code)
			}
			quotedDuplicate := map[string]any{
				"send_at":          due,
				"personalizations": []map[string]any{{"to": []map[string]string{{"email": `"User@tag"@example.test`}}}},
				"mail_settings":    map[string]any{"bcc": map[string]any{"enable": true, "email": `"User@tag"@EXAMPLE.test`}},
			}
			if w := f.request(validPayload(t, quotedDuplicate)); w.Code != http.StatusBadRequest {
				t.Fatalf("quoted domain-case duplicate returned %d", w.Code)
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
				t.Fatal("duplicate request left work")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_identity_schedule BEFORE INSERT ON scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
				t.Fatal(err)
			}
			if w := f.request(validPayload(t, fields)); w.Code != http.StatusInternalServerError {
				t.Fatalf("failed queue write returned %d", w.Code)
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
				t.Fatal("failed queue write left partial work")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_identity_schedule`); err != nil {
				t.Fatal(err)
			}
			if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
				t.Fatalf("queue recovery returned %d: %s", w.Code, w.Body.String())
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || len(f.messages(t)) != 0 {
				t.Fatalf("scheduled work count=%d err=%v", len(queued), err)
			}
			var payload string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, queued[0].ID).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			var saved struct {
				Captures []storage.EmailCapture `json:"captures"`
			}
			if err := json.Unmarshal([]byte(payload), &saved); err != nil || len(saved.Captures) != 1 || len(saved.Captures[0].BlindCopies) != 1 || saved.Captures[0].BlindCopies[0].Address != "user@tag@example.test" {
				t.Fatalf("scheduled blind copy lost: %v", err)
			}
			if mode != "standalone" {
				found := false
				for _, address := range saved.Captures[0].CallbackRecipients {
					if address == `"user@tag"@example.test` {
						found = true
					}
				}
				if !found {
					t.Fatal("scheduled quoted callback recipient lost its addr-spec")
				}
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("scheduled work crossed environments")
				}
			}
		})
	}
}
