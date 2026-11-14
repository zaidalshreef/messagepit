package postmark

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

const validClientTemplate = `{"Name":"Welcome","Alias":"welcome","Subject":"Hello {{name}}","TextBody":"Hi {{name}}","HtmlBody":"<p>{{name}}</p>"}`

func (f validationFixture) createTemplate(body io.Reader, secret, env string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/templates", body)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", env)
	}
	w := httptest.NewRecorder()
	CreateClientTemplate(w, r)
	return w
}

func (f validationFixture) getTemplate(identifier, secret, env string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/templates/"+identifier, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", env)
	}
	r = mux.SetURLVars(r, map[string]string{"template": identifier})
	w := httptest.NewRecorder()
	GetClientTemplate(w, r)
	return w
}

func TestCreateClientTemplateWorkflow(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			create := func(body, secret, env string) *httptest.ResponseRecorder {
				return f.createTemplate(strings.NewReader(body), secret, env)
			}
			if mode == "standalone" {
				if w := create(validClientTemplate, "", ""); w.Code != http.StatusNotFound {
					t.Fatalf("standalone returned %d", w.Code)
				}
				config.SendGridAPIKey = "synthetic-key"
				if w := create(validClientTemplate, "wrong", ""); w.Code != http.StatusUnauthorized {
					t.Fatalf("wrong key returned %d", w.Code)
				}
				if w := create(validClientTemplate, "synthetic-key", ""); w.Code != http.StatusNotFound {
					t.Fatalf("standalone configured returned %d", w.Code)
				}
				return
			}
			if mode == "local" {
				for _, secret := range []string{"", "wrong", f.viewer, "POSTMARK_API_TEST"} {
					if w := create(validClientTemplate, secret, f.env); w.Code != http.StatusUnauthorized {
						t.Fatalf("invalid writer returned %d", w.Code)
					}
				}
			} else if w := create(validClientTemplate, "POSTMARK_API_TEST", f.env); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("test token returned %d", w.Code)
			}
			w := create(validClientTemplate, f.writer, f.env)
			var summary clientTemplateSummary
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &summary) != nil || summary.TemplateID <= 0 || !summary.Active || summary.Name != "Welcome" || summary.TemplateType != "Standard" || summary.Alias == nil || *summary.Alias != "welcome" || summary.LayoutTemplate != nil {
				t.Fatalf("create returned %d: %s", w.Code, w.Body.String())
			}
			for _, id := range []string{"welcome", fmt.Sprint(summary.TemplateID)} {
				w = f.getTemplate(id, f.writer, f.env)
				if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Hello {{name}}") {
					t.Fatalf("get returned %d: %s", w.Code, w.Body.String())
				}
			}
			otherSecret := ""
			if mode == "local" {
				_, secret, err := storage.IssueServiceToken(context.Background(), f.other, "other", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				otherSecret = secret
			}
			if w := f.getTemplate("welcome", otherSecret, f.other); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Hello") {
				t.Fatalf("other environment read returned %d", w.Code)
			}
			payload := fmt.Sprintf(`{"From":"sender@example.test","To":"recipient@example.test","TemplateId":%d,"TemplateModel":{"name":"علي"}}`, summary.TemplateID)
			if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusOK {
				t.Fatalf("send returned %d: %s", w.Code, w.Body.String())
			}
			items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
			if err != nil || len(items) != 1 || items[0].Subject != "Hello علي" {
				t.Fatal("created template was not rendered into the shared inbox")
			}
			w = create(`{"Name":"No alias","Subject":"Subject","TextBody":"Body"}`, f.writer, f.env)
			var withoutAlias clientTemplateSummary
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &withoutAlias) != nil || withoutAlias.TemplateID <= 0 || withoutAlias.TemplateID == summary.TemplateID || withoutAlias.Alias != nil {
				t.Fatalf("aliasless create returned %d: %s", w.Code, w.Body.String())
			}
			if w := f.getTemplate(fmt.Sprint(withoutAlias.TemplateID), f.writer, f.env); w.Code != http.StatusOK {
				t.Fatalf("aliasless read returned %d", w.Code)
			}
		})
	}
}

func TestCreateClientTemplateInvalidAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	create := func(body string) *httptest.ResponseRecorder {
		return f.createTemplate(strings.NewReader(body), f.writer, f.env)
	}
	invalid := []string{
		`null`, `{}`, `{"Name":"x","Subject":"s","TextBody":"body","Alias":"123"}`,
		`{"Name":"x","Subject":"s","TextBody":"body","Alias":"bad alias"}`,
		`{"Name":"x","Subject":"s","TextBody":"body","TemplateType":"Layout"}`,
		`{"Name":"x","Subject":"s","TextBody":"body","LayoutTemplate":"base"}`,
		`{"Name":"x","Subject":"s","TextBody":"{{#broken}}"}`,
		`{"Name":"x","name":"y","Subject":"s","TextBody":"body"}`,
		`{"Name":"x","Subject":"s","TextBody":"body","Unknown":true}`,
		`{"Name":"x","Subject":"s","TextBody":"body"} {}`,
	}
	for _, body := range invalid {
		if w := create(body); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid request returned %d", w.Code)
		}
	}
	if w := create(strings.Repeat("x", maxClientTemplateValidationBytes+1)); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize returned %d", w.Code)
	}
	if _, err := f.db.Exec(`CREATE TRIGGER synthetic_identity_failure BEFORE INSERT ON template_client_identities BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := create(validClientTemplate); w.Code != http.StatusInternalServerError {
		t.Fatalf("identity failure returned %d", w.Code)
	}
	for _, table := range []string{"email_templates", "email_template_revisions", "template_client_identities"} {
		var count int
		if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failure left records in %s: %v", table, err)
		}
	}
	if _, err := f.db.Exec(`DROP TRIGGER synthetic_identity_failure`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE TRIGGER synthetic_missing_identity AFTER INSERT ON email_template_revisions BEGIN DELETE FROM template_client_identities WHERE TemplateID = NEW.TemplateID; END`); err != nil {
		t.Fatal(err)
	}
	if w := create(validClientTemplate); w.Code != http.StatusInternalServerError {
		t.Fatalf("missing identity returned %d", w.Code)
	}
	for _, table := range []string{"email_templates", "email_template_revisions", "template_client_identities"} {
		var count int
		if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("missing identity left records in %s: %v", table, err)
		}
	}
	if _, err := f.db.Exec(`DROP TRIGGER synthetic_missing_identity`); err != nil {
		t.Fatal(err)
	}
	if w := create(validClientTemplate); w.Code != http.StatusOK {
		t.Fatalf("retry returned %d: %s", w.Code, w.Body.String())
	}
	if w := create(validClientTemplate); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate alias returned %d", w.Code)
	}
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_templates`).Scan(&count); err != nil || count != 1 {
		t.Fatal("rejected requests created templates")
	}
}

type revokeOnRead struct {
	reader io.Reader
	revoke func()
	done   bool
}

func (r *revokeOnRead) Read(p []byte) (int, error) {
	if !r.done {
		r.done = true
		r.revoke()
	}
	return r.reader.Read(p)
}

func TestCreateClientTemplateRechecksRevocation(t *testing.T) {
	f := newValidationFixture(t, "local")
	body := &revokeOnRead{reader: strings.NewReader(validClientTemplate), revoke: func() {
		if err := storage.RevokeServiceToken(context.Background(), f.env, f.tokenID); err != nil {
			t.Fatal(err)
		}
	}}
	if w := f.createTemplate(body, f.writer, f.env); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked writer returned %d", w.Code)
	}
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_templates`).Scan(&count); err != nil || count != 0 {
		t.Fatal("revoked writer created a template")
	}
	_, secret, err := storage.IssueServiceToken(context.Background(), f.env, "replacement", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w := f.createTemplate(strings.NewReader(validClientTemplate), secret, f.env); w.Code != http.StatusOK {
		t.Fatalf("replacement writer returned %d: %s", w.Code, w.Body.String())
	}
}
