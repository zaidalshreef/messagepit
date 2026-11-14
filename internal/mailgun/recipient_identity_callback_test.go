package mailgun

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMailboxIdentityScopedCallbacks(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		for _, format := range []string{"multipart", "personalized", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				oldPolicy := config.ScopedEmailCallbackPolicyFile
				t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
				policy := filepath.Join(t.TempDir(), "policy.json")
				if err := os.WriteFile(policy, []byte(`{"targets":[{"environment_id":"`+h.env+`","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`), 0600); err != nil {
					t.Fatal(err)
				}
				config.ScopedEmailCallbackPolicyFile = policy
				var w *httptest.ResponseRecorder
				if format == "mime" {
					fields := []testField{textField("to", "User@example.test, user@example.test, User@EXAMPLE.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: User@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
					w = requestPersonalizedMIME(t, h, fields, h.env, h.writer)
				} else {
					fields := []testField{textField("from", "sender@example.test"), textField("to", "User@example.test"), textField("bcc", "user@example.test, User@EXAMPLE.test"), textField("subject", "Synthetic"), textField("text", "Body")}
					if format == "personalized" {
						fields = append(fields, textField("recipient-variables", `{"User@example.test":{}}`))
					}
					w = h.request(fields, h.env, h.writer)
				}
				if w.Code != http.StatusOK {
					t.Fatalf("request returned %d: %s", w.Code, w.Body.String())
				}
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				rows, err := db.Query(`SELECT Recipient, Events FROM email_callback_jobs ORDER BY Recipient`)
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				var recipients []string
				for rows.Next() {
					var recipient, encoded string
					if err := rows.Scan(&recipient, &encoded); err != nil {
						t.Fatal(err)
					}
					var events []struct {
						Body json.RawMessage `json:"body"`
					}
					if json.Unmarshal([]byte(encoded), &events) != nil || len(events) != 2 {
						t.Fatal("missing simulated event sequence")
					}
					for _, event := range events {
						var body []map[string]any
						if json.Unmarshal(event.Body, &body) != nil || len(body) != 1 || body[0]["email"] != recipient {
							t.Fatal("event recipient mismatch")
						}
					}
					recipients = append(recipients, recipient)
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(recipients, []string{"User@example.test", "user@example.test"}) {
					t.Fatalf("callback recipients=%q", recipients)
				}
			})
		}
	}
}

func TestMailboxIdentityScheduledMultipartCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"multipart", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				due := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
				var w *httptest.ResponseRecorder
				if format == "multipart" {
					fields := []testField{textField("from", "sender@example.test"), textField("to", "User@example.test"), textField("bcc", "user@example.test, User@EXAMPLE.test"), textField("subject", "Synthetic"), textField("text", "Body"), textField("o:deliverytime", due.Format(time.RFC1123Z))}
					w = h.request(fields, h.env, h.writer)
				} else {
					fields := []testField{textField("to", "User@example.test, user@example.test, User@EXAMPLE.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: User@example.test\r\nSubject: Synthetic\r\n\r\nBody")}, textField("o:deliverytime", due.Format(time.RFC1123Z))}
					w = requestPersonalizedMIME(t, h, fields, h.env, h.writer)
				}
				if w.Code != http.StatusOK {
					t.Fatalf("schedule returned %d", w.Code)
				}
				if len(batchCaptures(t, h)) != 0 {
					t.Fatal("scheduled message captured early")
				}
				queued, err := storage.ListScheduledEmails(context.Background(), h.env)
				if err != nil || len(queued) != 1 || queued[0].ID != w.Header().Get("X-MIM-DevLab-Scheduled-ID") {
					t.Fatal("scheduled message missing")
				}
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				var payload string
				if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, queued[0].ID).Scan(&payload); err != nil {
					t.Fatal(err)
				}
				var decoded struct {
					Captures []storage.EmailCapture `json:"captures"`
				}
				if err := json.Unmarshal([]byte(payload), &decoded); err != nil || len(decoded.Captures) != 1 {
					t.Fatal("invalid queued capture")
				}
				source := decoded.Captures[0].Source
				if source == nil || source.Domain != "example.test" || !reflect.DeepEqual(source.Recipients, []string{"User@example.test", "user@example.test"}) {
					t.Fatal("scheduled capture lost its exact source domain or envelope")
				}
				var blind []string
				for _, recipient := range decoded.Captures[0].BlindCopies {
					blind = append(blind, recipient.Address)
				}
				sort.Strings(blind)
				if !reflect.DeepEqual(blind, []string{"user@example.test"}) {
					t.Fatalf("scheduled blind recipients=%q", blind)
				}
			})
		}
	}
}
