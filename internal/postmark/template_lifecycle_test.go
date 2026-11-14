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

func (f validationFixture) mutateClientTemplate(method, identifier string, body io.Reader, secret, environment string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/templates/"+identifier, body)
	r.RemoteAddr = "127.0.0.1:1234"
	if method == http.MethodPut {
		r.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"template": identifier})
	w := httptest.NewRecorder()
	if method == http.MethodPut {
		UpdateClientTemplate(w, r)
	} else {
		DeleteClientTemplate(w, r)
	}
	return w
}

func TestClientTemplateLifecycle(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			put := func(id, body, secret, env string) *httptest.ResponseRecorder {
				return f.mutateClientTemplate(http.MethodPut, id, strings.NewReader(body), secret, env)
			}
			delete := func(id, secret, env string) *httptest.ResponseRecorder {
				return f.mutateClientTemplate(http.MethodDelete, id, nil, secret, env)
			}
			if mode == "standalone" {
				if w := put("welcome", `{}`, "", ""); w.Code != http.StatusNotFound {
					t.Fatalf("standalone PUT returned %d", w.Code)
				}
				config.SendGridAPIKey = "synthetic-key"
				if w := delete("welcome", "wrong", ""); w.Code != http.StatusUnauthorized {
					t.Fatalf("wrong key returned %d", w.Code)
				}
				if w := delete("welcome", "synthetic-key", ""); w.Code != http.StatusNotFound {
					t.Fatalf("standalone DELETE returned %d", w.Code)
				}
				return
			}
			create := func(body string) clientTemplateSummary {
				t.Helper()
				w := f.createTemplate(strings.NewReader(body), f.writer, f.env)
				var summary clientTemplateSummary
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &summary) != nil {
					t.Fatalf("create returned %d: %s", w.Code, w.Body.String())
				}
				return summary
			}
			layout := create(`{"Name":"Shell","Alias":"shell","TemplateType":"Layout","TextBody":"Before {{{ @content }}}"}`)
			item := create(`{"Name":"Welcome","Alias":"welcome","Subject":"Hello {{name}}","TextBody":"Original {{name}}","LayoutTemplate":"shell"}`)
			if mode == "local" {
				for _, secret := range []string{"", "wrong", f.viewer, "POSTMARK_API_TEST"} {
					if w := put("welcome", `{"Name":"Denied"}`, secret, f.env); w.Code != http.StatusUnauthorized {
						t.Fatalf("invalid writer PUT returned %d", w.Code)
					}
					if w := delete("welcome", secret, f.env); w.Code != http.StatusUnauthorized {
						t.Fatalf("invalid writer DELETE returned %d", w.Code)
					}
				}
			} else if w := put("welcome", `{"Name":"Denied"}`, "POSTMARK_API_TEST", f.env); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("test token PUT returned %d", w.Code)
			}
			otherSecret := ""
			if mode == "local" {
				_, secret, err := storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				otherSecret = secret
			}
			if w := put("welcome", `{"Name":"Cross"}`, otherSecret, f.other); w.Code != http.StatusNotFound {
				t.Fatalf("cross-scope PUT returned %d", w.Code)
			}
			if w := delete("welcome", otherSecret, f.other); w.Code != http.StatusNotFound {
				t.Fatalf("cross-scope DELETE returned %d", w.Code)
			}
			if w := delete("shell", f.writer, f.env); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("used layout DELETE returned %d", w.Code)
			} else {
				var response result
				if json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != 1130 {
					t.Fatalf("used layout DELETE returned incorrect error: %s", w.Body.String())
				}
			}
			w := put("welcome", `{"TextBody":"Updated {{name}}"}`, f.writer, f.env)
			var updated clientTemplateSummary
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &updated) != nil || updated.TemplateID != item.TemplateID || updated.Alias == nil || *updated.Alias != "welcome" || updated.LayoutTemplate == nil || *updated.LayoutTemplate != "shell" {
				t.Fatalf("partial PUT returned %d: %s", w.Code, w.Body.String())
			}
			w = f.getTemplate(fmt.Sprint(item.TemplateID), f.writer, f.env)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Updated {{name}}") || !strings.Contains(w.Body.String(), "Hello {{name}}") {
				t.Fatalf("partial update lost content: %d", w.Code)
			}
			w = put("welcome", `{"Alias":"renamed","LayoutTemplate":null}`, f.writer, f.env)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &updated) != nil || updated.TemplateID != item.TemplateID || updated.Alias == nil || *updated.Alias != "renamed" || updated.LayoutTemplate != nil {
				t.Fatalf("rename/detach returned %d: %s", w.Code, w.Body.String())
			}
			if w := f.getTemplate("welcome", f.writer, f.env); w.Code != http.StatusNotFound {
				t.Fatalf("old alias returned %d", w.Code)
			}
			if w := put(fmt.Sprint(item.TemplateID), `{"LayoutTemplate":"shell"}`, f.writer, f.env); w.Code != http.StatusOK {
				t.Fatalf("reattach returned %d: %s", w.Code, w.Body.String())
			}
			payload := fmt.Sprintf(`{"From":"sender@example.test","To":"recipient@example.test","TemplateId":%d,"TemplateModel":{"name":"Ali"}}`, item.TemplateID)
			if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusOK {
				t.Fatalf("send after update returned %d", w.Code)
			}
			if w := delete("renamed", f.writer, f.env); w.Code != http.StatusOK {
				t.Fatalf("DELETE returned %d: %s", w.Code, w.Body.String())
			} else {
				var response result
				if json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != 0 {
					t.Fatal("invalid DELETE response")
				}
			}
			if w := f.getTemplate(fmt.Sprint(item.TemplateID), f.writer, f.env); w.Code != http.StatusNotFound {
				t.Fatalf("deleted ID returned %d", w.Code)
			}
			if w := delete("shell", f.writer, f.env); w.Code != http.StatusOK {
				t.Fatalf("detached layout DELETE returned %d", w.Code)
			}
			if w := delete(fmt.Sprint(layout.TemplateID), f.writer, f.env); w.Code != http.StatusNotFound {
				t.Fatalf("repeated DELETE returned %d", w.Code)
			}
		})
	}
}

func TestClientTemplateUpdateInvalidAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	if w := f.createTemplate(strings.NewReader(validClientTemplate), f.writer, f.env); w.Code != http.StatusOK {
		t.Fatal("setup create failed")
	}
	for _, body := range []string{
		`{}`, `null`, `[]`, `{"TemplateType":"Standard"}`, `{"Name":true}`, `{"Name":"x","name":"y"}`,
		`{"Name":"x","Unknown":true}`, `{"Alias":"123"}`, `{"LayoutTemplate":"bad alias"}`,
		`{"TemplateType":"Layout","Name":"x"}`, `{"Name":null}`, `{"Subject":null}`, `{"TextBody":null,"HtmlBody":null}`,
		`{"TextBody":"{{#broken}}"}`, `{"LayoutTemplate":"missing"}`, `{"Name":"x"} {}`,
	} {
		w := f.mutateClientTemplate(http.MethodPut, "welcome", strings.NewReader(body), f.writer, f.env)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid PUT returned %d for %q", w.Code, body)
		}
	}
	if w := f.mutateClientTemplate(http.MethodPut, "welcome", strings.NewReader(strings.Repeat("x", maxClientTemplateValidationBytes+1)), f.writer, f.env); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize returned %d", w.Code)
	}
	var revision int
	if err := f.db.QueryRow(`SELECT Revision FROM email_templates WHERE EnvironmentID=? AND Reference='welcome'`, f.env).Scan(&revision); err != nil || revision != 1 {
		t.Fatal("invalid updates changed the template")
	}
	w := f.mutateClientTemplate(http.MethodPut, "welcome", strings.NewReader(`{"Alias":null}`), f.writer, f.env)
	var summary clientTemplateSummary
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &summary) != nil || summary.Alias != nil {
		t.Fatalf("alias clear/recovery returned %d: %s", w.Code, w.Body.String())
	}
}

func requireTemplateError(t *testing.T, w *httptest.ResponseRecorder, status, code int) {
	t.Helper()
	var response result
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != code {
		t.Fatalf("got HTTP %d: %s; want HTTP %d / code %d", w.Code, w.Body.String(), status, code)
	}
}

func TestClientTemplateLayoutFieldsAndErrorCodes(t *testing.T) {
	f := newValidationFixture(t, "local")
	create := func(body string) *httptest.ResponseRecorder {
		return f.createTemplate(strings.NewReader(body), f.writer, f.env)
	}
	put := func(alias, body string) *httptest.ResponseRecorder {
		return f.mutateClientTemplate(http.MethodPut, alias, strings.NewReader(body), f.writer, f.env)
	}
	for _, field := range []string{`"Subject":null`, `"Subject":""`, `"subject":"forbidden"`, `"LayoutTemplate":null`, `"LayoutTemplate":""`, `"layouttemplate":"shell"`} {
		body := `{"Name":"Shell","Alias":"shell","TemplateType":"Layout","TextBody":"{{{ @content }}}",` + field + `}`
		requireTemplateError(t, create(body), http.StatusUnprocessableEntity, 1123)
	}
	if w := create(`{"Name":"Shell","Alias":"shell","TemplateType":"Layout","TextBody":"{{{ @content }}}"}`); w.Code != http.StatusOK {
		t.Fatalf("layout create after rejected fields returned %d", w.Code)
	}
	for _, body := range []string{`{"Subject":null}`, `{"Subject":""}`, `{"subject":"forbidden"}`, `{"LayoutTemplate":null}`, `{"LayoutTemplate":""}`, `{"layouttemplate":"shell"}`} {
		requireTemplateError(t, put("shell", body), http.StatusUnprocessableEntity, 1123)
	}
	var revision int
	if err := f.db.QueryRow(`SELECT Revision FROM email_templates WHERE Reference='shell'`).Scan(&revision); err != nil || revision != 1 {
		t.Fatal("rejected layout fields changed the revision")
	}
	if w := put("shell", `{"TextBody":"Before {{{ @content }}}"}`); w.Code != http.StatusOK {
		t.Fatalf("layout update after rejected fields returned %d: %s", w.Code, w.Body.String())
	}
	if w := create(validClientTemplate); w.Code != http.StatusOK {
		t.Fatalf("standard template create returned %d", w.Code)
	}
	requireTemplateError(t, create(validClientTemplate), http.StatusUnprocessableEntity, 1122)
	requireTemplateError(t, put("welcome", `{"Alias":"shell"}`), http.StatusUnprocessableEntity, 1122)
	requireTemplateError(t, put("welcome", `{"LayoutTemplate":"missing"}`), http.StatusUnprocessableEntity, 1101)
	requireTemplateError(t, create(`{"Name":"Missing layout","Subject":"s","TextBody":"body","LayoutTemplate":"missing"}`), http.StatusUnprocessableEntity, 1101)

	// Fill the remaining capacity with synthetic templates so the adapter's
	// actual storage limit, rather than a mocked error, is exercised.
	_, err := f.db.Exec(`WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x < ?)
		INSERT INTO email_templates (ID,EnvironmentID,Name,Reference,Subject,TextBody,HTMLBody,Revision,Created,Updated,Kind,LayoutID)
		SELECT 'limit-'||x,?,'Synthetic','limit-'||x,'subject','body','',1,0,0,'Standard','' FROM n`, storage.MaxEmailTemplates-2, f.env)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"Name":"Retry","Alias":"retry","Subject":"s","TextBody":"body"}`
	requireTemplateError(t, create(body), http.StatusUnprocessableEntity, 1105)
	if _, err := f.db.Exec(`DELETE FROM email_templates WHERE ID='limit-1'`); err != nil {
		t.Fatal(err)
	}
	if w := create(body); w.Code != http.StatusOK {
		t.Fatalf("retry after freeing capacity returned %d: %s", w.Code, w.Body.String())
	}
}

func TestClientTemplateRetryPreservesRevisionAndLayoutSnapshot(t *testing.T) {
	f := newValidationFixture(t, "local")
	create := func(body string) clientTemplateSummary {
		t.Helper()
		w := f.createTemplate(strings.NewReader(body), f.writer, f.env)
		var item clientTemplateSummary
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &item) != nil {
			t.Fatalf("create returned %d: %s", w.Code, w.Body.String())
		}
		return item
	}
	put := func(identifier, body string, expected int) {
		t.Helper()
		w := f.mutateClientTemplate(http.MethodPut, identifier, strings.NewReader(body), f.writer, f.env)
		if w.Code != expected {
			t.Fatalf("PUT returned %d: %s", w.Code, w.Body.String())
		}
	}
	checkRevision := func(revision int, layout string) {
		t.Helper()
		var actual int
		var savedLayout string
		err := f.db.QueryRow(`SELECT t.Revision, r.LayoutText FROM email_templates t JOIN email_template_revisions r ON r.TemplateID=t.ID AND r.Revision=t.Revision WHERE t.EnvironmentID=? AND t.Reference='welcome'`, f.env).Scan(&actual, &savedLayout)
		if err != nil || actual != revision || savedLayout != layout {
			t.Fatalf("revision/layout = %d/%q, err=%v; want %d/%q", actual, savedLayout, err, revision, layout)
		}
	}
	create(`{"Name":"Shell","Alias":"shell","TemplateType":"Layout","TextBody":"One {{{ @content }}}"}`)
	item := create(`{"Name":"Welcome","Alias":"welcome","Subject":"Hello","TextBody":"Body","LayoutTemplate":"shell"}`)
	put("welcome", `{"TextBody":"Edited"}`, http.StatusOK)
	checkRevision(2, "One {{{ @content }}}")
	put("welcome", `{"TextBody":"Edited"}`, http.StatusOK)
	checkRevision(2, "One {{{ @content }}}")
	put("shell", `{"TextBody":"Two {{{ @content }}}"}`, http.StatusOK)
	put("welcome", `{"TextBody":"Edited"}`, http.StatusOK)
	checkRevision(3, "Two {{{ @content }}}")
	put("welcome", `{"TextBody":"Edited"}`, http.StatusOK)
	checkRevision(3, "Two {{{ @content }}}")
	put("welcome", `{"Alias":"renamed"}`, http.StatusOK)
	put("welcome", `{"Alias":"renamed"}`, http.StatusNotFound)
	put(fmt.Sprint(item.TemplateID), `{"Alias":"renamed"}`, http.StatusOK)
	var revision int
	if err := f.db.QueryRow(`SELECT Revision FROM email_templates WHERE EnvironmentID=? AND Reference='renamed'`, f.env).Scan(&revision); err != nil || revision != 4 {
		t.Fatalf("retry by retained numeric identity changed revision: %d, %v", revision, err)
	}
}
