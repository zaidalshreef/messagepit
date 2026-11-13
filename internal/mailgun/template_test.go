package mailgun

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestMultipartTemplateCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = filepath.Join(t.TempDir(), "multipart-template.db"), "", false, true, 0, ""
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic template")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("environment missing")
	}
	env := environments[0].ID
	actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	_, err = storage.CreateEmailTemplate(actor, env, storage.EmailTemplate{Name: "Welcome template", Reference: "welcome-v1", Subject: "Welcome {{name}}", Text: "Text {{name}} from {{user.city}}", HTML: "<p>{{name}}</p>"})
	if err != nil {
		t.Fatal(err)
	}
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", "one@example.test"),
		textField("template", "welcome-v1"), textField("v:name", "Legacy"), textField("v:campaign", "Synthetic"),
		textField("t:variables", `{"name":"<علي>","user":{"city":"Riyadh"},"unused":"private-template-only"}`),
	}
	body, contentType := testMultipart(t, fields)
	r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("X-DevLab-Environment", env)
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("template request returned %d: %s", w.Code, w.Body.String())
	}
	items, err := storage.ListEnvironmentMessages(env, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected one scoped capture: %v", err)
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || message.Subject != "Welcome <علي>" || !strings.Contains(message.Text, "Text <علي> from Riyadh") || !strings.Contains(message.HTML, "&lt;علي&gt;") || message.CaptureMetadata["name"] != "Legacy" {
		t.Fatal("rendered content, escaping, or metadata did not match")
	}
	raw, err := storage.GetMessageRaw(items[0].ID)
	if err != nil || bytes.Contains(raw, []byte("private-template-only")) {
		t.Fatal("template-only model leaked into raw MIME")
	}
}
