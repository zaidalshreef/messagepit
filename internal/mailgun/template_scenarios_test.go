package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

type templateHarness struct {
	t                                       *testing.T
	mode                                    string
	env, other, writer, viewer, otherWriter string
	token                                   storage.ServiceToken
	actor                                   context.Context
}

func newTemplateHarness(t *testing.T, mode string) *templateHarness {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = filepath.Join(t.TempDir(), "template-cases.db"), "", mode == "local", mode == "open", 0, ""
	if mode == "standalone" {
		config.SendGridAPIKey = "synthetic-legacy-key"
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	h := &templateHarness{t: t, mode: mode}
	if mode == "standalone" {
		h.writer = config.SendGridAPIKey
		return h
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic template cases")
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range []*string{&h.env, &h.other} {
		project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", i))
		if err != nil {
			t.Fatal(err)
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("environment missing")
		}
		*target = environments[0].ID
	}
	h.actor = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	if mode == "local" {
		h.token, h.writer, err = storage.IssueServiceToken(ctx, h.env, "writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		_, h.viewer, err = storage.IssueServiceToken(ctx, h.env, "viewer", access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		_, h.otherWriter, err = storage.IssueServiceToken(ctx, h.other, "other", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		h.actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: h.token.ID, EnvironmentID: h.env, Role: h.token.Role})
	}
	return h
}

func (h *templateHarness) add(input storage.EmailTemplate) {
	h.t.Helper()
	if _, err := storage.CreateEmailTemplate(h.actor, h.env, input); err != nil {
		h.t.Fatal(err)
	}
}

func (h *templateHarness) request(fields []testField, env, secret string) *httptest.ResponseRecorder {
	h.t.Helper()
	body, contentType := testMultipart(h.t, fields)
	r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	if env != "" {
		r.Header.Set("X-DevLab-Environment", env)
	}
	if secret != "" {
		r.SetBasicAuth("api", secret)
	}
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	return w
}

func (h *templateHarness) captures() []storage.MessageSummary {
	h.t.Helper()
	items, err := storage.ListEnvironmentMessages(h.env, 0, 0, 100)
	if err != nil {
		h.t.Fatal(err)
	}
	return items
}

func templateFields(identifier string) []testField {
	return []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", identifier), textField("t:variables", `{"name":"Synthetic"}`)}
}

func TestMultipartTemplateSelectionAndValidation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			if mode == "standalone" {
				if w := h.request(templateFields("welcome"), "", h.writer); w.Code != http.StatusBadRequest {
					t.Fatalf("standalone returned %d", w.Code)
				}
				return
			}
			h.add(storage.EmailTemplate{Name: "Welcome name", Reference: "welcome", Subject: "From reference {{name}}", Text: "Body"})
			h.add(storage.EmailTemplate{Name: "welcome", Reference: "other-reference", Subject: "From name", Text: "Body"})
			h.add(storage.EmailTemplate{Name: "Duplicate", Reference: "first", Subject: "First", Text: "Body"})
			h.add(storage.EmailTemplate{Name: "Duplicate", Reference: "second", Subject: "Second", Text: "Body"})
			h.add(storage.EmailTemplate{Name: "رسالة الترحيب", Subject: "Arabic {{name}}", Text: "Body"})
			for _, test := range []struct{ identifier, subject string }{
				{"welcome", "From reference Synthetic"}, {"Welcome name", "From reference Synthetic"}, {"رسالة الترحيب", "Arabic Synthetic"},
			} {
				if w := h.request(templateFields(test.identifier), h.env, h.writer); w.Code != http.StatusOK {
					t.Fatalf("%s returned %d", test.identifier, w.Code)
				}
				items := h.captures()
				found := false
				for _, item := range items {
					if item.Subject == test.subject {
						found = true
					}
				}
				if !found {
					t.Fatalf("%s did not select expected template", test.identifier)
				}
			}
			count := len(h.captures())
			invalid := [][]testField{
				templateFields("Duplicate"), templateFields("missing"),
				append(templateFields("welcome"), textField("template", "welcome")),
				append(templateFields("welcome"), textField("t:variables", `{}`)),
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `[]`)},
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `null`)},
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `{"name":"a","name":"b"}`)},
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `{"name":"\ud800"}`)},
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `{"name":"bad\r\nBcc: hidden@example.test"}`)},
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `{"name":"bad\tname"}`)},
				append(templateFields("welcome"), textField("t:text", "maybe")),
				append(templateFields("welcome"), textField("t:version", "v1")),
				append(templateFields("welcome"), textField("recipient-variables", `{}`)),
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Normal"), textField("text", "Body"), textField("t:variables", `{}`)},
				{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "welcome"), textField("t:variables", `{"value":"`+strings.Repeat("x", 17<<10)+`"}`)},
			}
			for i, fields := range invalid {
				if w := h.request(fields, h.env, h.writer); w.Code != http.StatusBadRequest || len(h.captures()) != count {
					t.Errorf("invalid case %d returned %d or stored a message", i, w.Code)
				}
			}
			if mode == "local" {
				if w := h.request(templateFields("welcome"), h.env, h.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
				if w := h.request(templateFields("welcome"), h.other, h.otherWriter); w.Code != http.StatusBadRequest {
					t.Fatalf("other environment returned %d", w.Code)
				}
				if w := h.request(templateFields("welcome"), h.other, h.writer); w.Code != http.StatusOK {
					t.Fatalf("credential scope was overridden: %d", w.Code)
				}
				if other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10); err != nil || len(other) != 0 {
					t.Fatal("capture escaped token scope")
				}
			} else if w := h.request(templateFields("welcome"), h.other, ""); w.Code != http.StatusBadRequest {
				t.Fatalf("other environment returned %d", w.Code)
			}
		})
	}
}

func TestMultipartTemplateBodiesAndRecovery(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			h.add(storage.EmailTemplate{Name: "HTML only", Reference: "html-only", Subject: "{{missing}}", HTML: "<h1>Hello {{name}}</h1><p>Visit <a href=\"https://example.test/path\">the site</a></p>"})
			fields := templateFields("html-only")
			fields = append(fields, textField("subject", "Literal {{name}}"), textField("t:text", "yes"), textField("bcc", "blind@example.test"), textField("o:tag", "synthetic"), testField{name: "attachment", filename: "report.txt", contentType: "text/plain", data: []byte("synthetic")})
			w := h.request(fields, h.env, h.writer)
			var result struct {
				ID string `json:"id"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" {
				t.Fatalf("text fallback returned %d", w.Code)
			}
			items := h.captures()
			if len(items) != 1 {
				t.Fatal("expected one capture")
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Subject != "Literal {{name}}" || !strings.Contains(message.Text, "Hello Synthetic") || len(message.Bcc) != 1 || len(message.Attachments) != 1 || len(message.Tags) != 1 {
				t.Fatal("generated text or envelope data was incorrect")
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !bytes.Contains(raw, []byte("text/plain")) || bytes.Contains(raw, []byte("blind@example.test")) {
				t.Fatal("generated MIME body or Bcc privacy failed")
			}
			override := append(templateFields("html-only"), textField("subject", "Override"), textField("text", "Literal {{name}} text"), textField("html", "<b>Literal {{name}}</b>"))
			if w := h.request(override, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("body override returned %d", w.Code)
			}
			found := false
			for _, item := range h.captures() {
				if item.Subject == "Override" {
					captured, err := storage.ReadMessage(item.ID)
					if err != nil || !strings.Contains(captured.Text, "Literal {{name}} text") || !strings.Contains(captured.HTML, "Literal {{name}}") {
						t.Fatal("body override was not literal")
					}
					found = true
				}
			}
			if !found {
				t.Fatal("body override capture missing")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`UPDATE email_templates SET Subject='' WHERE EnvironmentID=? AND Reference='html-only'`, h.env); err != nil {
				t.Fatal(err)
			}
			if w := h.request(fields, h.env, h.writer); w.Code != http.StatusInternalServerError || len(h.captures()) != 2 {
				t.Fatal("corrupt template did not fail safely")
			}
			if _, err := db.Exec(`UPDATE email_templates SET Subject='{{missing}}' WHERE EnvironmentID=? AND Reference='html-only'`, h.env); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`CREATE TRIGGER reject_multipart_template BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := h.request(fields, h.env, h.writer); w.Code != http.StatusInternalServerError || len(h.captures()) != 2 {
				t.Fatal("write failure left a capture")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_multipart_template`); err != nil {
				t.Fatal(err)
			}
			if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK || len(h.captures()) != 3 {
				t.Fatal("write failure did not recover")
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_multipart_template AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, h.token.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if w := h.request(fields, h.env, h.writer); w.Code != http.StatusUnauthorized || len(h.captures()) != 3 {
					t.Fatal("in-flight revocation did not roll back")
				}
				if _, err := storage.ActiveServiceToken(context.Background(), h.token.ID); err != nil {
					t.Fatal("credential state did not roll back")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_multipart_template`); err != nil {
					t.Fatal(err)
				}
				if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK || len(h.captures()) != 4 {
					t.Fatal("revocation rollback did not recover")
				}
				if err := storage.RevokeServiceToken(context.Background(), h.env, h.token.ID); err != nil {
					t.Fatal(err)
				}
				if w := h.request(fields, h.env, h.writer); w.Code != http.StatusUnauthorized {
					t.Fatal("revoked token captured")
				}
			}
		})
	}
}

func TestMultipartTemplateOptionBudget(t *testing.T) {
	h := newTemplateHarness(t, "open")
	h.add(storage.EmailTemplate{Name: "Budget", Reference: "budget", Subject: "Budget", Text: "Body"})
	model := map[string]string{"a": strings.Repeat("x", 4000), "b": strings.Repeat("x", 4000), "c": strings.Repeat("x", 4000), "d": strings.Repeat("x", 4000), "e": ""}
	initial, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	target := maxCustomHeaderBytes - len("t:variables")
	if len(initial) > target {
		t.Fatal("fixture exceeds option budget")
	}
	model["e"] = strings.Repeat("x", target-len(initial))
	atLimit, err := json.Marshal(model)
	if err != nil || len(atLimit) != target {
		t.Fatal("fixture did not reach the option budget")
	}
	base := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "budget")}
	if w := h.request(append(append([]testField{}, base...), textField("t:variables", string(atLimit))), h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("exact option budget returned %d", w.Code)
	}
	model["e"] += "x"
	overLimit, _ := json.Marshal(model)
	if w := h.request(append(append([]testField{}, base...), textField("t:variables", string(overLimit))), h.env, ""); w.Code != http.StatusBadRequest || len(h.captures()) != 1 {
		t.Fatal("oversized option budget captured a message")
	}
	if w := h.request(append(append([]testField{}, base...), textField("t:variables", `{}`)), h.env, ""); w.Code != http.StatusOK || len(h.captures()) != 2 {
		t.Fatal("option budget did not recover")
	}
}

func TestTemplatePlainTextBoundsAndNoNetwork(t *testing.T) {
	var requests atomic.Int64
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer receiver.Close()
	source := `<h1>Welcome</h1><p>Open <a href="` + receiver.URL + `/synthetic">the page</a></p><img src="` + receiver.URL + `/image">`
	text, err := templatePlainText(source)
	if err != nil || !strings.Contains(text, "Welcome") || !strings.Contains(text, "the page") || requests.Load() != 0 {
		t.Fatal("local text generation failed or contacted a URL")
	}
	for _, source := range []string{strings.Repeat("x", 256<<10+1), strings.Repeat("<p>x</p>", 1001)} {
		if _, err := templatePlainText(source); err == nil {
			t.Fatal("text generation accepted excessive work")
		}
	}
	if _, err := templatePlainText("<p>Retry</p>"); err != nil {
		t.Fatalf("text generation did not recover: %v", err)
	}
}
