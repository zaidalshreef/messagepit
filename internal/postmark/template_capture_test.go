package postmark

import (
	"context"
	"database/sql"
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
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestTemplateEmailCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = filepath.Join(t.TempDir(), "template-capture.db"), "", mode == "local", mode == "open", 0, ""
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-legacy-key"
			}
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var env, other, writer, viewer, otherWriter string
			var writerToken storage.ServiceToken
			actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic templates")
				if err != nil {
					t.Fatal(err)
				}
				for i, target := range []*string{&env, &other} {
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
				if mode == "local" {
					var err error
					writerToken, writer, err = storage.IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					_, viewer, err = storage.IssueServiceToken(ctx, env, "viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					_, otherWriter, err = storage.IssueServiceToken(ctx, other, "other", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: writerToken.ID, EnvironmentID: env, Role: writerToken.Role})
				}
				for _, template := range []storage.EmailTemplate{
					{Name: "Welcome", Reference: "welcome-v1", Subject: "Hello {{name}}", Text: "Text {{name}} {{#each items}}[{{@index}}={{this.value}}]{{else}}No items{{/each}}", HTML: `<style>p { color: red; }</style><p>{{name}}</p>{{#each items}}<b>{{@index}}={{this.value}}</b>{{else}}<i>No items</i>{{/each}}`},
					{Name: "Receipt", Reference: "1234", Subject: "Receipt {{name}}", Text: "Receipt text"},
				} {
					if _, err := storage.CreateEmailTemplate(actor, env, template); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				writer = config.SendGridAPIKey
			}
			request := func(batch bool, body, environment, secret string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, "/email/withTemplate", strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", "application/json")
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set(tokenHeader, secret)
				}
				w := httptest.NewRecorder()
				if batch {
					CreateTemplateBatch(w, r)
				} else {
					CreateTemplateMessage(w, r)
				}
				return w
			}
			single := `{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"<علي>","items":[{"value":"<one>"},{"value":"two"}]},"Tag":"synthetic","Metadata":{"scenario":"reference"},"Attachments":[{"Name":"note.txt","Content":"dGVzdA==","ContentType":"text/plain"}]}`
			if mode == "standalone" {
				if w := request(false, single, "", writer); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("standalone template returned %d", w.Code)
				}
				return
			}
			if mode == "local" {
				if w := request(false, single, env, viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
				if w := request(false, single, other, otherWriter); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("cross-environment returned %d", w.Code)
				}
			} else if w := request(false, single, other, ""); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("cross-environment returned %d", w.Code)
			}
			w := request(false, single, env, writer)
			var one result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &one) != nil || one.ErrorCode != 0 || one.MessageID == "" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("single returned %d: %s", w.Code, w.Body.String())
			}
			items, err := storage.ListEnvironmentMessages(env, 0, 0, 100)
			if err != nil || len(items) != 1 {
				t.Fatalf("single count %d: %v", len(items), err)
			}
			captured, err := storage.GetMessage(items[0].ID)
			if err != nil || captured.Subject != "Hello <علي>" || !strings.Contains(captured.Text, "[0=<one>][1=two]") || !strings.Contains(captured.HTML, "&lt;علي&gt;") || !strings.Contains(captured.HTML, "<b>0=&lt;one&gt;</b><b>1=two</b>") || !strings.Contains(strings.ReplaceAll(captured.HTML, " ", ""), `style="color:red`) || len(captured.Attachments) != 1 {
				t.Fatal("rendered single did not match")
			}
			batch := `{"Messages":[{"From":"sender@example.test","To":"two@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"Two"},"InlineCss":false},{"From":"sender@example.test","To":"missing@example.test","TemplateAlias":"missing","TemplateModel":{}},{"From":"sender@example.test","To":"three@example.test","TemplateId":1234,"TemplateAlias":"missing","TemplateModel":{"name":"Three"}},{"From":"sender@example.test","To":"bad@example.test","TemplateAlias":"welcome-v1","TemplateModel":null}]}`
			w = request(true, batch, env, writer)
			var results []result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 4 || results[0].ErrorCode != 0 || results[1].ErrorCode != 1101 || results[2].ErrorCode != 0 || results[3].ErrorCode == 0 {
				t.Fatalf("mixed batch returned %d: %s", w.Code, w.Body.String())
			}
			items, err = storage.ListEnvironmentMessages(env, 0, 0, 100)
			if err != nil || len(items) != 3 {
				t.Fatal("mixed batch stored wrong number")
			}
			foundUnchanged, foundNumeric := false, false
			for _, item := range items {
				message, err := storage.GetMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if message.Subject == "Hello Two" {
					foundUnchanged = strings.Contains(message.HTML, "<style>") && strings.Contains(message.Text, "Text Two No items") && strings.Contains(message.HTML, "<i>No items</i>")
				}
				if message.Subject == "Receipt Three" {
					foundNumeric = true
				}
			}
			if !foundUnchanged || !foundNumeric {
				t.Fatal("CSS opt-out or numeric ID precedence failed")
			}
			for _, invalid := range []string{
				`{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"x","items":false}}`,
				`{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"x\r\nBcc: bad"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{},"Headers":[{"Name":"Bcc","Value":"hidden@example.test"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{},"Subject":"override"}`,
				`{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"x","name":"y"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TemplateAlias":"welcome-v1","TemplateModel":{},"InlineCss":null}`,
			} {
				if w := request(false, invalid, env, writer); w.Code != http.StatusUnprocessableEntity {
					t.Errorf("invalid template request returned %d", w.Code)
				}
			}
			for _, invalid := range []string{
				`[]`, `{"Messages":null}`, `{"Messages":[],"messages":[]}`, `{"Messages":[],"extra":true}`,
				`{"Messages":[` + strings.Repeat(`{},`, 500) + `{}` + `]}`,
			} {
				if w := request(true, invalid, env, writer); w.Code != http.StatusUnprocessableEntity || storage.CountTotal() != 3 {
					t.Errorf("invalid batch returned %d or changed captures", w.Code)
				}
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`UPDATE email_templates SET Subject='' WHERE EnvironmentID=? AND Reference='welcome-v1'`, env); err != nil {
				t.Fatal(err)
			}
			if w := request(false, single, env, writer); w.Code != http.StatusInternalServerError || storage.CountTotal() != 3 {
				t.Fatal("unreadable template was treated as a validation failure or captured")
			}
			if _, err := db.Exec(`UPDATE email_templates SET Subject='Hello {{name}}' WHERE EnvironmentID=? AND Reference='welcome-v1'`, env); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`CREATE TRIGGER reject_template_reference_capture BEFORE INSERT ON mailbox WHEN NEW.Subject = 'Hello Fail' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			failing := `{"Messages":[{"From":"sender@example.test","To":"a@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"First"}},{"From":"sender@example.test","To":"b@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"Fail"}}]}`
			if w := request(true, failing, env, writer); w.Code != http.StatusInternalServerError || storage.CountTotal() != 3 {
				t.Fatal("failed batch did not roll back")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_template_reference_capture`); err != nil {
				t.Fatal(err)
			}
			if w := request(true, failing, env, writer); w.Code != http.StatusOK || storage.CountTotal() != 5 {
				t.Fatal("batch retry failed")
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_reference_capture AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '%s'; END`, writerToken.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if w := request(false, single, env, writer); w.Code != http.StatusUnauthorized || storage.CountTotal() != 5 {
					t.Fatal("in-flight revocation did not roll back capture")
				}
				if _, err := storage.ActiveServiceToken(ctx, writerToken.ID); err != nil {
					t.Fatal("rollback did not restore the credential")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_reference_capture`); err != nil {
					t.Fatal(err)
				}
				if w := request(false, single, env, writer); w.Code != http.StatusOK || storage.CountTotal() != 6 {
					t.Fatal("capture did not recover after revocation rollback")
				}
				if err := storage.RevokeServiceToken(ctx, env, writerToken.ID); err != nil {
					t.Fatal(err)
				}
				if w := request(false, single, env, writer); w.Code != http.StatusUnauthorized {
					t.Fatal("revoked writer captured")
				}
			}
		})
	}
}
