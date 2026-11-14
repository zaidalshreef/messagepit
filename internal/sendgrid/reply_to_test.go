package sendgrid

import (
	"context"
	"fmt"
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

func TestReplyAddressesAndValidation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "reply-to.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			var environment, secret string
			if mode != "standalone" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic reply tests")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Reply tests")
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
			request := func(fields map[string]any) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(validPayload(t, fields)))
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
			valid := []map[string]any{
				{"subject": "single", "reply_to": map[string]string{"email": "one@example.test", "name": "فريق الدعم"}},
				{"subject": "multiple", "reply_to_list": []map[string]string{{"email": "first@example.test", "name": "First"}, {"email": "second@example.test", "name": "Second"}}},
				{"subject": "empty", "reply_to_list": []map[string]string{}},
			}
			for _, fields := range valid {
				if response := request(fields); response.Code != http.StatusAccepted {
					t.Fatalf("valid reply-to returned %d: %s", response.Code, response.Body.String())
				}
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
			want := map[string][]struct{ email, name string }{
				"single":   {{"one@example.test", "فريق الدعم"}},
				"multiple": {{"first@example.test", "First"}, {"second@example.test", "Second"}},
				"empty":    {},
			}
			if len(messages) != len(want) {
				t.Fatalf("got %d captures, want %d", len(messages), len(want))
			}
			for _, summary := range messages {
				expected, ok := want[summary.Subject]
				if !ok {
					t.Fatalf("unexpected subject %q", summary.Subject)
				}
				if len(summary.ReplyTo) != len(expected) {
					t.Errorf("%s has %d reply addresses, want %d", summary.Subject, len(summary.ReplyTo), len(expected))
					continue
				}
				for i, item := range expected {
					if summary.ReplyTo[i].Address != item.email || summary.ReplyTo[i].Name != item.name {
						t.Errorf("%s reply address %d differs", summary.Subject, i)
					}
				}
			}
			tooMany := make([]map[string]string, 1001)
			for i := range tooMany {
				tooMany[i] = map[string]string{"email": fmt.Sprintf("reply-%d@example.test", i)}
			}
			invalid := map[string]map[string]any{
				"both fields":       {"reply_to": map[string]string{"email": "one@example.test"}, "reply_to_list": []map[string]string{{"email": "two@example.test"}}},
				"both with empty":   {"reply_to": map[string]string{"email": "one@example.test"}, "reply_to_list": []map[string]string{}},
				"null single":       {"reply_to": nil},
				"null list":         {"reply_to_list": nil},
				"missing email":     {"reply_to": map[string]string{"name": "Synthetic"}},
				"invalid email":     {"reply_to_list": []map[string]string{{"email": "not-an-email"}}},
				"folded email":      {"reply_to": map[string]string{"email": "one@example.test\r\n\t"}},
				"name injection":    {"reply_to": map[string]string{"email": "one@example.test", "name": "Admin\r\nBcc: hidden@example.test"}},
				"duplicate address": {"reply_to_list": []map[string]string{{"email": "same@example.test"}, {"email": "same@EXAMPLE.test"}}},
				"too many":          {"reply_to_list": tooMany},
			}
			for name, fields := range invalid {
				t.Run(name, func(t *testing.T) {
					response := request(fields)
					if response.Code != http.StatusBadRequest {
						t.Errorf("invalid reply-to returned %d, want 400", response.Code)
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

func TestReplyToListAtLimitIsPreserved(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "reply-limit.db"), "", false, false, 0
	setup()
	defer storage.Close()
	addresses := make([]map[string]string, 1000)
	for i := range addresses {
		addresses[i] = map[string]string{"email": fmt.Sprintf("reply-%d@example.test", i)}
	}
	response := makeRequest(t, validPayload(t, map[string]any{"reply_to_list": addresses}), "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("reply-to list at limit returned %d: %s", response.Code, response.Body.String())
	}
	messages := listMessages(t)
	if len(messages) != 1 || len(messages[0].ReplyTo) != len(addresses) {
		t.Fatalf("reply-to list at limit was not preserved")
	}
}
