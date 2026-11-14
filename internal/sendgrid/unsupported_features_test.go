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

func TestRejectsUnsupportedTemplateAndInvalidSchedulingBeforeCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "unsupported.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic unsupported features")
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
			request := func(payload map[string]any) *httptest.ResponseRecorder {
				t.Helper()
				body, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(string(body)))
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
					"from": map[string]string{"email": "sender@example.test"}, "subject": "Synthetic",
					"content": []map[string]string{{"type": "text/plain", "value": "Hello -name-"}},
					"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "first@example.test"}}},
						{"to": []map[string]string{{"email": "second@example.test"}}},
					},
				}
			}
			for _, field := range []struct {
				name  string
				value any
			}{
				{"template_id", "d-0123456789abcdef0123456789abcdef"}, {"send_at", time.Now().Add(73 * time.Hour).Unix()},
				{"substitutions", map[string]string{"-name-": "synthetic"}}, {"dynamic_template_data", map[string]any{"name": "synthetic"}},
				{"template_id", nil}, {"send_at", nil},
			} {
				p := base()
				p[field.name] = field.value
				response := request(p)
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), field.name) {
					t.Errorf("unsupported root %s returned %d without a clear error", field.name, response.Code)
				}
			}
			for _, field := range []struct {
				name  string
				value any
			}{
				{"template_id", "d-0123456789abcdef0123456789abcdef"}, {"send_at", time.Now().Add(73 * time.Hour).Unix()},
				{"dynamic_template_data", map[string]any{"name": "synthetic"}}, {"send_at", nil},
			} {
				p := base()
				p["personalizations"].([]map[string]any)[1][field.name] = field.value
				response := request(p)
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), field.name) {
					t.Errorf("unsupported later personalization %s returned %d without a clear error", field.name, response.Code)
				}
			}
			if count := storage.CountTotal(); count != 0 {
				t.Fatalf("unsupported requests stored %d messages", count)
			}
			if response := request(base()); response.Code != http.StatusAccepted {
				t.Fatalf("supported message returned %d", response.Code)
			}
			if count := storage.CountTotal(); count != 2 {
				t.Fatalf("supported message stored %d captures, want 2", count)
			}
		})
	}
}
