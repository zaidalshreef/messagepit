package sendgrid

import (
	"context"
	"encoding/json"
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

func TestSendGridBlindRecipientsRemainInspectableAndScoped(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "sendgrid-bcc.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, other, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic Bcc tests")
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"Allowed", "Other"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatalf("environment: %v", err)
					}
					if name == "Allowed" {
						environment = envs[0].ID
					} else {
						other = envs[0].ID
					}
				}
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, environment, "synthetic writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			payload := `{"from":{"email":"sender@example.test"},"subject":"Synthetic Bcc","content":[{"type":"text/plain","value":"Synthetic message"}],"personalizations":[{"to":[{"email":"one@example.test"}],"cc":[{"email":"copy@example.test"}],"bcc":[{"email":"blind-one@example.test","name":"فريق الاختبار"},{"email":"blind-two@example.test"}]},{"to":[{"email":"two@example.test"}],"bcc":[{"email":"other-blind@example.test"}]}]}`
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
			if w.Code != http.StatusAccepted {
				t.Fatalf("capture returned HTTP %d", w.Code)
			}
			verify := func(stage string) {
				t.Helper()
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
				if len(messages) != 2 {
					t.Fatalf("%s: got %d captures, want two", stage, len(messages))
				}
				for _, summary := range messages {
					if len(summary.To) != 1 {
						t.Fatalf("%s: recipient missing", stage)
					}
					message, err := storage.ReadMessage(summary.ID)
					if err != nil {
						t.Fatal(err)
					}
					raw, err := storage.GetMessageRaw(summary.ID)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(strings.ToLower(string(raw)), "bcc:") || strings.Contains(string(raw), "blind-one@example.test") || strings.Contains(string(raw), "blind-two@example.test") || strings.Contains(string(raw), "other-blind@example.test") {
						t.Errorf("%s: blind recipient leaked into raw MIME", stage)
					}
					switch summary.To[0].Address {
					case "one@example.test":
						if len(summary.Bcc) != 2 || len(message.Bcc) != 2 || summary.Bcc[0].Address != "blind-one@example.test" || message.Bcc[0].Name != "فريق الاختبار" || message.Bcc[1].Address != "blind-two@example.test" {
							t.Errorf("%s: first personalization lost its blind recipients", stage)
						}
					case "two@example.test":
						if len(summary.Bcc) != 1 || len(message.Bcc) != 1 || message.Bcc[0].Address != "other-blind@example.test" {
							t.Errorf("%s: second personalization lost or mixed blind recipients", stage)
						}
					default:
						t.Errorf("%s: unexpected recipient", stage)
					}
				}
				for _, query := range []string{"bcc:blind-one@example.test", "blind-one@example.test"} {
					var found []storage.MessageSummary
					if mode == "standalone" {
						found, _, err = storage.Search(query, "UTC", 0, 0, 100)
					} else {
						found, _, err = storage.SearchEnvironmentMessages(environment, query, "UTC", 0, 0, 100)
					}
					if err != nil || len(found) != 1 || len(found[0].To) != 1 || found[0].To[0].Address != "one@example.test" {
						t.Errorf("%s: blind recipient search %q did not find the right message: %v", stage, query, err)
					}
					if mode != "standalone" {
						hidden, _, err := storage.SearchEnvironmentMessages(other, query, "UTC", 0, 0, 100)
						if err != nil || len(hidden) != 0 {
							t.Errorf("%s: another environment saw blind recipients", stage)
						}
					}
				}
			}
			verify("after capture")
			storage.ReindexAll()
			verify("after reindex")
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			verify("after restart")
		})
	}
}

func TestSendGridBlindRecipientExpansionIsBounded(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	large, err := json.Marshal(map[string]any{
		"from": map[string]string{"email": "sender@example.test"}, "subject": "Synthetic",
		"content": []map[string]string{{"type": "text/plain", "value": "Synthetic"}},
		"personalizations": []map[string]any{{
			"to":  []map[string]string{{"email": "one@example.test"}, {"email": "two@example.test"}, {"email": "three@example.test"}},
			"bcc": []map[string]string{{"email": "blind@example.test", "name": strings.Repeat("x", 6<<20)}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "blind-budget.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic blind budget")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Project")
				if err != nil {
					t.Fatal(err)
				}
				envs, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(envs) != 1 {
					t.Fatalf("environment: %v", err)
				}
				environment = envs[0].ID
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, environment, "synthetic writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			request := func(body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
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
			if response := request(string(large)); response.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("expanded blind-recipient data returned HTTP %d", response.Code)
			}
			if count := storage.CountTotal(); count != 0 {
				t.Fatalf("oversized blind-recipient request stored %d captures", count)
			}
			if response := request(validPayload(t, nil)); response.Code != http.StatusAccepted {
				t.Fatalf("normal retry returned HTTP %d", response.Code)
			}
		})
	}
}
