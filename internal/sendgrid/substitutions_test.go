package sendgrid

import (
	"context"
	"encoding/json"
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

func TestPersonalizedSubstitutions(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "substitutions.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic personalization")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Scope")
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
			request := func(fields map[string]any) *httptest.ResponseRecorder {
				t.Helper()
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
			base := func() map[string]any {
				return map[string]any{
					"subject":     "Hello -name- -nested-",
					"reply_to":    map[string]string{"email": "reply+-id-@example.test", "name": "Support -name-"},
					"headers":     map[string]string{"X-Synthetic": "-name-"},
					"custom_args": map[string]string{"example": "-name-"},
					"content":     []map[string]string{{"type": "text/plain", "value": "Hello -name-; -nested-"}, {"type": "text/html", "value": "<p>مرحبا -name-</p>"}},
					"attachments": []map[string]string{{"content": "c3ludGhldGljIC1uYW1lLQ==", "filename": "example.txt", "type": "text/plain"}},
					"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "one@example.test"}}, "substitutions": map[string]string{"-name-": "Alice", "-id-": "one", "-nested-": "-name-"}},
						{"to": []map[string]string{{"email": "two@example.test"}}, "subject": "Welcome -name-", "substitutions": map[string]string{"-name-": "بدر", "-id-": "two", "-nested-": "unused"}},
					},
				}
			}
			if response := request(base()); response.Code != http.StatusAccepted {
				t.Fatalf("personalized send returned %d: %s", response.Code, response.Body.String())
			}
			var messages []storage.MessageSummary
			var err error
			if mode == "standalone" {
				messages = listMessages(t)
			} else {
				messages, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
			}
			if err != nil || len(messages) != 2 {
				t.Fatalf("captures: %d, %v", len(messages), err)
			}
			for _, summary := range messages {
				message, err := storage.GetMessage(summary.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(summary.To) != 1 || len(summary.ReplyTo) != 1 {
					t.Fatal("recipient or reply address missing")
				}
				name, id, subject, text := "Alice", "one", "Hello Alice -name-", "Hello Alice; -name-"
				if summary.To[0].Address == "two@example.test" {
					name, id, subject, text = "بدر", "two", "Welcome بدر", "Hello بدر; unused"
				}
				if summary.Subject != subject || summary.ReplyTo[0].Address != "reply+"+id+"@example.test" || summary.ReplyTo[0].Name != "Support "+name || !strings.Contains(message.Text, text) || !strings.Contains(message.HTML, "مرحبا "+name) {
					t.Errorf("personalization was not preserved for %s", summary.To[0].Address)
				}
				raw, err := storage.GetMessageRaw(summary.ID)
				if err != nil || !strings.Contains(string(raw), "X-Synthetic: -name-") || !strings.Contains(string(raw), `"example":"-name-"`) {
					t.Error("unrelated headers or metadata were changed")
				}
				if len(message.Attachments) != 1 {
					t.Fatal("attachment missing")
				}
				part, err := storage.GetAttachmentPart(summary.ID, message.Attachments[0].PartID)
				if err != nil || string(part.Content) != "synthetic -name-" {
					t.Fatal("attachment content changed during substitution")
				}
			}
			many := map[string]string{}
			for i := 0; i < 551; i++ {
				many[fmt.Sprintf("key-%d", i)] = "value"
			}
			for name, value := range map[string]any{
				"null": nil, "array": []string{"value"}, "number": map[string]any{"-name-": 1},
				"null value": map[string]any{"-name-": nil}, "empty key": map[string]string{"": "value"},
				"too many": many, "too large": map[string]string{"key": strings.Repeat("x", 100001)},
				"subject injection": map[string]string{"-name-": "bad\r\nBcc: hidden@example.test"},
				"reply injection":   map[string]string{"-id-": "bad\r\nBcc: hidden@example.test"},
			} {
				t.Run(name, func(t *testing.T) {
					fields := base()
					fields["personalizations"].([]map[string]any)[1]["substitutions"] = value
					response := request(fields)
					if response.Code != http.StatusBadRequest {
						t.Errorf("invalid substitution returned %d", response.Code)
					}
					if count := storage.CountTotal(); count != 2 {
						t.Errorf("invalid request stored captures: %d", count)
					}
				})
			}
			large := base()
			large["content"] = []map[string]string{{"type": "text/plain", "value": strings.Repeat("-name-", 500000)}}
			large["personalizations"].([]map[string]any)[1]["substitutions"] = map[string]string{"-name-": strings.Repeat("x", 100)}
			if response := request(large); response.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("expanded request returned %d, want 413", response.Code)
			}
			if count := storage.CountTotal(); count != 2 {
				t.Errorf("oversized request stored captures: %d", count)
			}
			if response := request(base()); response.Code != http.StatusAccepted || storage.CountTotal() != 4 {
				t.Errorf("valid retry failed after rejection: %d", response.Code)
			}
		})
	}
}

func TestSubstitutionBoundariesAndDeterministicReplacement(t *testing.T) {
	limit := make(map[string]string, 550)
	for i := 0; i < 550; i++ {
		limit[fmt.Sprintf("key-%03d", i)] = "value"
	}
	atCount, err := json.Marshal(limit)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{string(atCount), `{"k":"` + strings.Repeat("x", 99999) + `"}`, `{}`, `{"k":"\ud83d\ude00"}`} {
		replacer, err := parseSubstitutions(json.RawMessage(raw))
		if err != nil {
			t.Errorf("valid boundary was rejected: %v", err)
			continue
		}
		_ = replacer.Replace("unchanged")
	}
	for _, raw := range []string{`{"same":"first","same":"second"}`, "{\"key\":\"\xff\"}", `{"k":"\ud800"}`, `{"k":"` + strings.Repeat("x", 100000) + `"}`} {
		if _, err := parseSubstitutions(json.RawMessage(raw)); err == nil {
			t.Error("invalid substitutions were accepted")
		}
	}
	replacer, err := parseSubstitutions(json.RawMessage(`{"ab":"short","abc":"long","next":"ab"}`))
	if err != nil || replacer.Replace("abc next") != "long ab" {
		t.Errorf("overlapping or recursive replacement was inconsistent: %v", err)
	}
}
