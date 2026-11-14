package postmark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestClientLayoutWorkflow(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			create := func(body string) *clientTemplateSummary {
				t.Helper()
				w := f.createTemplate(strings.NewReader(body), f.writer, f.env)
				var item clientTemplateSummary
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &item) != nil {
					t.Fatalf("create returned %d: %s", w.Code, w.Body.String())
				}
				return &item
			}
			layout := create(`{"Name":"Shell","Alias":"shell","TemplateType":"Layout","TextBody":"{{company}} {{{ @content }}}","HtmlBody":"<main>{{{ @content }}}</main>"}`)
			if layout.TemplateType != "Layout" || layout.LayoutTemplate != nil {
				t.Fatal("layout type was not returned")
			}
			item := create(`{"Name":"Welcome","Alias":"welcome","Subject":"Hello {{name}}","TextBody":"Dear {{name}}","HtmlBody":"<b>{{name}}</b>","LayoutTemplate":"shell"}`)
			if item.TemplateType != "Standard" || item.LayoutTemplate == nil || *item.LayoutTemplate != "shell" {
				t.Fatal("layout alias was not returned")
			}
			w := f.getTemplate("welcome", f.viewer, f.env)
			var detail clientTemplateResult
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.LayoutTemplate == nil || *detail.LayoutTemplate != "shell" {
				t.Fatalf("detail returned %d: %s", w.Code, w.Body.String())
			}
			for query, want := range map[string]string{"?TemplateType=Layout": "Shell", "?LayoutTemplate=shell": "Welcome", "?TemplateType=Standard": "Welcome"} {
				w := templateReadRequest(f, "/templates"+query, "", f.env, f.viewer)
				var page clientTemplatePage
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.TotalCount != 1 || page.Templates[0].Name != want {
					t.Fatalf("filtered list %q returned %d: %s", query, w.Code, w.Body.String())
				}
			}
			model := `{"name":"<Ali>","company":"MIM"}`
			preview := `{"TemplateType":"Layout","TextBody":"{{company}} {{{ @content }}}","HtmlBody":"<main>{{{ @content }}}</main>","TestRenderModel":` + model + `}`
			w = validateDraftRequest(f, preview, f.viewer)
			var validation clientTemplateValidationResult
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &validation) != nil || !validation.AllContentIsValid || validation.TextBody.RenderedContent != "MIM [Template @content goes here]" || validation.HtmlBody.RenderedContent != "<main>[Template @content goes here]</main>" || validation.SuggestedTemplateModelComplete {
				t.Fatalf("layout preview returned %d: %s", w.Code, w.Body.String())
			}
			preview = `{"Subject":"Hello {{name}}","TextBody":"Dear {{name}}","HtmlBody":"<b>{{name}}</b>","LayoutTemplate":"shell","TestRenderModel":` + model + `}`
			w = validateDraftRequest(f, preview, f.viewer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &validation) != nil || !validation.AllContentIsValid || validation.TextBody.RenderedContent != "MIM Dear <Ali>" || validation.HtmlBody.RenderedContent != "<main><b>&lt;Ali&gt;</b></main>" || validation.SuggestedTemplateModelComplete {
				t.Fatalf("composed preview returned %d: %s", w.Code, w.Body.String())
			}
			payload := fmt.Sprintf(`{"From":"sender@example.test","To":"recipient@example.test","TemplateId":%d,"TemplateModel":%s}`, item.TemplateID, model)
			if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusOK {
				t.Fatalf("send returned %d: %s", w.Code, w.Body.String())
			}
			messages, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
			if err != nil || len(messages) != 1 {
				t.Fatal("message not captured")
			}
			message, err := storage.ReadMessage(messages[0].ID)
			if err != nil || message.Text != "MIM Dear <Ali>" || message.HTML != "<main><b>&lt;Ali&gt;</b></main>" {
				t.Fatalf("wrong captured content: %#v, %v", message, err)
			}
			payload = fmt.Sprintf(`{"From":"sender@example.test","To":"recipient@example.test","TemplateId":%d,"TemplateModel":{}}`, layout.TemplateID)
			if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("direct layout send returned %d", w.Code)
			}
			if w := f.createTemplate(strings.NewReader(`{"Name":"Bad","Subject":"S","TextBody":"Body","LayoutTemplate":"missing"}`), f.writer, f.env); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("missing layout returned %d", w.Code)
			}
			if w := f.getTemplate("shell", "", f.other); mode == "open" && w.Code != http.StatusNotFound {
				t.Fatalf("layout crossed environments: %d", w.Code)
			}
			actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			if mode == "local" {
				actor = websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
			}
			saved, _, err := storage.GetEmailClientTemplate(actor, f.env, "shell")
			if err != nil {
				t.Fatal(err)
			}
			saved.Text = "Updated {{{ @content }}}"
			if _, err := storage.UpdateEmailTemplate(actor, f.env, saved.ID, saved.Revision, saved); err != nil {
				t.Fatal(err)
			}
			standard, _, err := storage.GetEmailClientTemplate(actor, f.env, "welcome")
			if err != nil {
				t.Fatal(err)
			}
			standard.Name = "Updated welcome"
			if updated, err := storage.UpdateEmailTemplate(actor, f.env, standard.ID, standard.Revision, standard); err != nil || updated.LayoutID != saved.ID {
				t.Fatalf("updating a client-read template lost its layout: %v", err)
			}
			w = validateDraftRequest(f, preview, f.viewer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &validation) != nil || validation.TextBody.RenderedContent != "Updated Dear <Ali>" {
				t.Fatalf("updated layout preview returned %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestLayoutValidationCombinedOutputLimit(t *testing.T) {
	f := newValidationFixture(t, "open")
	part := "{{#items}}" + strings.Repeat("x", 6000) + "{{/items}}{{{ @content }}}"
	input := map[string]any{
		"TemplateType": "Layout", "TextBody": part, "HtmlBody": part,
		"InlineCssForHtmlTestRender": false, "TestRenderModel": map[string]any{"items": make([]int, 100)},
	}
	// Nonzero items make each section render; the two individually valid
	// results must still obey the combined output limit.
	for i := range input["TestRenderModel"].(map[string]any)["items"].([]int) {
		input["TestRenderModel"].(map[string]any)["items"].([]int)[i] = 1
	}
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if w := validateDraftRequest(f, string(body), ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("combined preview returned %d", w.Code)
	}
	if w := validateDraftRequest(f, `{"TemplateType":"Layout","TextBody":"{{{ @content }}}"}`, ""); w.Code != http.StatusOK {
		t.Fatalf("layout preview did not recover: %d", w.Code)
	}
}

func TestClientLayoutRevocationHidesStoredState(t *testing.T) {
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	layout, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "{{{ @content }}}"})
	if err != nil {
		t.Fatal(err)
	}
	standard, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Body", LayoutID: layout.ID})
	if err != nil {
		t.Fatal(err)
	}
	body := &revokeOnRead{reader: strings.NewReader(`{"Name":"Attempt","Subject":"Subject","TextBody":"Body","LayoutTemplate":"missing"}`), revoke: func() {
		if err := storage.RevokeServiceToken(ctx, f.env, f.tokenID); err != nil {
			t.Fatal(err)
		}
	}}
	if w := f.createTemplate(body, f.writer, f.env); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "Layout") {
		t.Errorf("revoked create exposed layout state: %d %s", w.Code, w.Body.String())
	}
	if err := storage.DeleteEmailTemplate(actor, f.env, layout.ID); !errors.Is(err, storage.ErrEnvironmentNotFound) {
		t.Errorf("revoked delete exposed in-use state: %v", err)
	}
	input := storage.EmailTemplate{Name: "Changed", Reference: "welcome", Subject: "Subject", Text: "Body", LayoutID: "missing"}
	if _, err := storage.UpdateEmailTemplate(actor, f.env, standard.ID, standard.Revision, input); !errors.Is(err, storage.ErrEnvironmentNotFound) {
		t.Errorf("revoked update exposed layout state: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE email_templates SET TextBody='corrupt' WHERE ID=?`, layout.ID); err != nil {
		t.Fatal(err)
	}
	input.LayoutID = layout.ID
	if _, err := storage.UpdateEmailTemplate(actor, f.env, standard.ID, standard.Revision, input); !errors.Is(err, storage.ErrEnvironmentNotFound) {
		t.Errorf("revoked update exposed corrupt layout state: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE email_templates SET TextBody='{{{ @content }}}' WHERE ID=?`, layout.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_templates WHERE EnvironmentID=?`, f.env).Scan(&count); err != nil || count != 2 {
		t.Fatal("revoked attempts changed templates")
	}
	_, replacement, err := storage.IssueServiceToken(ctx, f.env, "replacement", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w := f.createTemplate(strings.NewReader(`{"Name":"Attempt","Subject":"Subject","TextBody":"Body","LayoutTemplate":"missing"}`), replacement, f.env); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("authorized invalid layout returned %d", w.Code)
	}
	if w := f.createTemplate(strings.NewReader(`{"Name":"Retry","Subject":"Subject","TextBody":"Body","LayoutTemplate":"shell"}`), replacement, f.env); w.Code != http.StatusOK {
		t.Fatalf("authorized retry returned %d: %s", w.Code, w.Body.String())
	}
}
