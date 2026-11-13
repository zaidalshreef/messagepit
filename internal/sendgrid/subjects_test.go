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

func TestPersonalizedSubjectsAndAtomicValidation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "subjects.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			var environment, secret string
			if mode != "standalone" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic subject tests")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Subject isolation")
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
			withDefault := `{"from":{"email":"sender@example.test"},"subject":"Default subject","personalizations":[{"to":[{"email":"one@example.test"}],"subject":"رسالة خاصة"},{"to":[{"email":"two@example.test"}]}],"content":[{"type":"text/plain","value":"Synthetic body"}]}`
			if response := request(withDefault); response.Code != http.StatusAccepted {
				t.Fatalf("subject override returned %d: %s", response.Code, response.Body.String())
			}
			var initial []storage.MessageSummary
			if mode == "standalone" {
				initial = listMessages(t)
			} else {
				var err error
				initial, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, message := range initial {
				if len(message.To) == 1 && message.To[0].Address == "one@example.test" && message.Subject != "رسالة خاصة" {
					t.Errorf("personalized subject was lost: got %q", message.Subject)
				}
			}
			withoutDefault := `{"from":{"email":"sender@example.test"},"personalizations":[{"to":[{"email":"three@example.test"}],"subject":"Third subject"},{"to":[{"email":"four@example.test"}],"subject":"Fourth subject"}],"content":[{"type":"text/plain","value":"Synthetic body"}]}`
			if response := request(withoutDefault); response.Code != http.StatusAccepted {
				t.Fatalf("per-personalization subjects returned %d: %s", response.Code, response.Body.String())
			}
			want := map[string]string{"one@example.test": "رسالة خاصة", "two@example.test": "Default subject", "three@example.test": "Third subject", "four@example.test": "Fourth subject"}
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
				if len(message.To) != 1 || message.Subject != want[message.To[0].Address] {
					t.Fatalf("subject did not match recipient: %+v", message)
				}
				delete(want, message.To[0].Address)
			}
			if len(want) != 0 {
				t.Fatalf("missing captures: %v", want)
			}
			invalid := map[string]string{
				"missing subject in second personalization": `{"from":{"email":"sender@example.test"},"personalizations":[{"to":[{"email":"one@example.test"}],"subject":"First"},{"to":[{"email":"two@example.test"}]}]}`,
				"empty override":    `{"from":{"email":"sender@example.test"},"subject":"Default","personalizations":[{"to":[{"email":"one@example.test"}],"subject":""}]}`,
				"empty default":     `{"from":{"email":"sender@example.test"},"subject":"","personalizations":[{"to":[{"email":"one@example.test"}],"subject":"First"}]}`,
				"null override":     `{"from":{"email":"sender@example.test"},"subject":"Default","personalizations":[{"to":[{"email":"one@example.test"}],"subject":null}]}`,
				"null default":      `{"from":{"email":"sender@example.test"},"subject":null,"personalizations":[{"to":[{"email":"one@example.test"}],"subject":"First"}]}`,
				"injected override": `{"from":{"email":"sender@example.test"},"subject":"Default","personalizations":[{"to":[{"email":"one@example.test"}],"subject":"First\r\nBcc: hidden@example.test"}]}`,
			}
			for name, payload := range invalid {
				t.Run(name, func(t *testing.T) {
					response := request(payload)
					if response.Code != http.StatusBadRequest {
						t.Fatalf("invalid subject returned %d, want 400", response.Code)
					}
					assertJSONError(t, response)
				})
			}
			if count := storage.CountTotal(); count != 4 {
				t.Fatalf("invalid request changed capture count to %d", count)
			}
		})
	}
}
