package sendgrid

import (
	"context"
	"database/sql"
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
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedDynamicTemplateCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "dynamic-template.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic template capture")
			if err != nil {
				t.Fatal(err)
			}
			var envs []string
			for _, name := range []string{"One", "Two"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				items, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(items) != 1 {
					t.Fatal("environment missing")
				}
				envs = append(envs, items[0].ID)
			}
			var writer storage.ServiceToken
			var secret, viewer, otherSecret string
			actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			if mode == "local" {
				writer, secret, err = storage.IssueServiceToken(ctx, envs[0], "writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				_, viewer, err = storage.IssueServiceToken(ctx, envs[0], "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				_, otherSecret, err = storage.IssueServiceToken(ctx, envs[1], "other writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: writer.ID, EnvironmentID: writer.EnvironmentID, Role: writer.Role})
			}
			template, err := storage.CreateEmailTemplate(actor, envs[0], storage.EmailTemplate{Name: "Welcome", Subject: "Hello {{name}}", Text: "Text for {{name}} {{#each items}}[{{@index}}={{this.value}}]{{else}}No items{{/each}}", HTML: "<p>{{name}}</p>{{#each items}}<b>{{@index}}={{this.value}}</b>{{else}}<i>No items</i>{{/each}}"})
			if err != nil {
				t.Fatal(err)
			}
			payload := func() map[string]any {
				return map[string]any{"from": map[string]string{"email": "sender@example.test"}, "template_id": template.ID,
					"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "one@example.test"}}, "dynamic_template_data": map[string]any{"name": "Alice", "items": []map[string]string{{"value": "<one>"}, {"value": "two"}}}},
						{"to": []map[string]string{{"email": "two@example.test"}}, "dynamic_template_data": map[string]any{"name": "<بدر>", "items": []string{}}},
					},
				}
			}
			send := func(fields map[string]any, environment, credential string) *httptest.ResponseRecorder {
				t.Helper()
				body, err := json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(string(body)))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environment)
				} else {
					r.Header.Set("Authorization", "Bearer "+credential)
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			if mode == "open" {
				if w := send(payload(), envs[1], ""); w.Code != http.StatusBadRequest {
					t.Fatalf("other environment used template: %d", w.Code)
				}
			} else {
				if w := send(payload(), envs[0], viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer sent template: %d", w.Code)
				}
				if w := send(payload(), envs[1], otherSecret); w.Code != http.StatusBadRequest {
					t.Fatalf("other environment used template: %d", w.Code)
				}
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_second_template_capture BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) > 0 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := send(payload(), envs[0], secret); w.Code != http.StatusInternalServerError || storage.CountTotal() != 0 {
				t.Fatal("storage failure did not roll back template batch")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_second_template_capture`); err != nil {
				t.Fatal(err)
			}
			if w := send(payload(), envs[0], secret); w.Code != http.StatusAccepted {
				t.Fatalf("template send returned %d: %s", w.Code, w.Body.String())
			}
			items, err := storage.ListEnvironmentMessages(envs[0], 0, 0, 100)
			if err != nil || len(items) != 2 {
				t.Fatalf("captures: %d, %v", len(items), err)
			}
			for _, item := range items {
				message, err := storage.GetMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				name, escaped, textItems, htmlItems := "Alice", "Alice", "[0=<one>][1=two]", "<b>0=&lt;one&gt;</b><b>1=two</b>"
				if item.To[0].Address == "two@example.test" {
					name, escaped = "<بدر>", "&lt;بدر&gt;"
					textItems, htmlItems = "No items", "<i>No items</i>"
				}
				if item.Subject != "Hello "+name || !strings.Contains(message.Text, "Text for "+name+" "+textItems) || !strings.Contains(message.HTML, "<p>"+escaped+"</p>"+htmlItems) {
					t.Fatal("capture did not match its personalized template")
				}
			}
			for label, value := range map[string]any{
				"null": nil, "array": []string{"x"}, "injection": map[string]any{"name": "bad\r\nBcc: x"}, "non-array loop": map[string]any{"name": "valid", "items": "wrong"},
			} {
				fields := payload()
				fields["personalizations"].([]map[string]any)[1]["dynamic_template_data"] = value
				if w := send(fields, envs[0], secret); w.Code != http.StatusBadRequest {
					t.Errorf("%s returned %d", label, w.Code)
				}
				if storage.CountTotal() != 2 {
					t.Fatal("invalid template request partially captured")
				}
			}
			fields := payload()
			fields["personalizations"].([]map[string]any)[1]["substitutions"] = map[string]string{"x": "y"}
			if w := send(fields, envs[0], secret); w.Code != http.StatusBadRequest || storage.CountTotal() != 2 {
				t.Fatal("mixed substitution modes were accepted")
			}
			if mode == "local" {
				if err := storage.RevokeServiceToken(ctx, envs[0], writer.ID); err != nil {
					t.Fatal(err)
				}
				if w := send(payload(), envs[0], secret); w.Code != http.StatusUnauthorized {
					t.Fatal("revoked credential captured a message")
				}
			}
		})
	}
}
