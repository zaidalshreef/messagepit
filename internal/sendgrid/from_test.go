package sendgrid

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestPersonalizedSendersAndValidation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "senders.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			var environment, secret string
			if mode != "standalone" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic sender tests")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Sender tests")
				if err != nil {
					t.Fatal(err)
				}
				envs, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(envs) != 1 {
					t.Fatalf("environment: %v", err)
				}
				environment = envs[0].ID
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, environment, "synthetic", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			request := func(payload string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(payload))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			payload := validPayload(t, map[string]any{
				"from": map[string]string{"email": "default@example.test", "name": "Default Sender"},
				"personalizations": []map[string]any{
					{"to": []map[string]string{{"email": "one@example.test"}}, "from": map[string]string{"email": "special@example.test", "name": "فريق المختبر"}},
					{"to": []map[string]string{{"email": "two@example.test"}}},
					{"to": []map[string]string{{"email": "three@example.test"}}, "from": map[string]string{"email": "plain@example.test"}},
				},
			})
			if response := request(payload); response.Code != http.StatusAccepted {
				t.Fatalf("sender override returned %d: %s", response.Code, response.Body.String())
			}
			want := map[string]struct{ email, name string }{
				"one@example.test":   {"special@example.test", "فريق المختبر"},
				"two@example.test":   {"default@example.test", "Default Sender"},
				"three@example.test": {"plain@example.test", ""},
			}
			var messages []storage.MessageSummary
			var err error
			if mode == "standalone" {
				messages = listMessages(t)
			} else {
				messages, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(messages) != len(want) {
				t.Fatalf("got %d captures, want %d", len(messages), len(want))
			}
			for _, message := range messages {
				if len(message.To) != 1 || message.From == nil {
					t.Errorf("captured message has no sender or a single recipient")
					continue
				}
				expected, ok := want[message.To[0].Address]
				if !ok || message.From.Address != expected.email || message.From.Name != expected.name {
					t.Errorf("sender did not match recipient %s: got %+v", message.To[0].Address, message.From)
				}
				delete(want, message.To[0].Address)
			}
			invalid := map[string]any{
				"null":            nil,
				"empty object":    map[string]string{},
				"invalid email":   map[string]string{"email": "not-an-email"},
				"header in email": map[string]string{"email": "a@example.test\r\nBcc: hidden@example.test"},
				"header in name":  map[string]string{"email": "a@example.test", "name": "Admin\r\nBcc: hidden@example.test"},
				"wrong type":      "sender@example.test",
			}
			for name, value := range invalid {
				t.Run(name, func(t *testing.T) {
					body := validPayload(t, map[string]any{"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "one@example.test"}}},
						{"to": []map[string]string{{"email": "two@example.test"}}, "from": value},
					}})
					response := request(body)
					if response.Code != http.StatusBadRequest {
						t.Errorf("invalid sender returned %d, want 400", response.Code)
					} else {
						assertJSONError(t, response)
					}
				})
			}
			if count := storage.CountTotal(); count != 3 {
				t.Errorf("invalid requests changed capture count to %d", count)
			}
		})
	}
}
