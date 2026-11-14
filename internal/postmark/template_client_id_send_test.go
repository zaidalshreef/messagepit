package postmark

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestSendByPersistedTemplateClientID(t *testing.T) {
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	template, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	var clientID int64
	if err := f.db.QueryRow(`SELECT ClientID FROM template_client_identities WHERE EnvironmentID=? AND TemplateID=?`, f.env, template.ID).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	payload := fmt.Sprintf(`{"From":"sender@example.test","To":"recipient@example.test","TemplateId":%d,"TemplateModel":{"name":"علي"}}`, clientID)
	if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusOK {
		t.Fatalf("client ID send returned %d", w.Code)
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 1 || items[0].Subject != "Hello علي" {
		t.Fatal("client ID resolved the wrong template")
	}
	updated, err := storage.UpdateEmailTemplate(actor, f.env, template.ID, template.Revision, storage.EmailTemplate{Name: template.Name, Reference: "renamed", Subject: template.Subject, Text: template.Text})
	if err != nil || updated.Reference != "renamed" {
		t.Fatal("template rename failed")
	}
	if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusOK {
		t.Fatalf("client ID changed after alias rename: %d", w.Code)
	}
	if w := f.request("/email/withTemplate", payload, f.viewer); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer sent a template: %d", w.Code)
	}
	_, other, err := storage.IssueServiceToken(ctx, f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email/withTemplate", payload, other); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("another environment used the client ID: %d", w.Code)
	}
	if err := storage.RevokeServiceToken(ctx, f.env, f.tokenID); err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked credential sent a template: %d", w.Code)
	}
}

func TestTemplateClientIDFailsClosedForDamagedMappings(t *testing.T) {
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	first, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "First", Reference: "1", Subject: "Private first", Text: "Synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Second", Reference: "second", Subject: "Private second", Text: "Synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	var secondID int64
	if err := f.db.QueryRow(`SELECT ClientID FROM template_client_identities WHERE TemplateID=?`, second.ID).Scan(&secondID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE template_client_identities SET ClientID=1 WHERE TemplateID=?`, second.ID); err != nil {
		t.Fatal(err)
	}
	const numeric = `{"From":"sender@example.test","To":"recipient@example.test","TemplateId":1,"TemplateModel":{}}`
	if w := f.request("/email/withTemplate", numeric, f.writer); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "Private") {
		t.Fatalf("ambiguous ID returned %d", w.Code)
	}
	f.assertEmpty(t)
	if _, err := f.db.Exec(`UPDATE template_client_identities SET ClientID=? WHERE TemplateID=?`, secondID, second.ID); err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email/withTemplate", numeric, f.writer); w.Code != http.StatusOK {
		t.Fatalf("existing numeric reference did not recover: %d", w.Code)
	}
	if _, err := f.db.Exec(`UPDATE template_client_identities SET EnvironmentID=? WHERE TemplateID=?`, f.other, first.ID); err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email/withTemplate", numeric, f.writer); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "Private") {
		t.Fatalf("moved identity returned %d", w.Code)
	}
	if _, err := f.db.Exec(`UPDATE template_client_identities SET EnvironmentID=? WHERE TemplateID=?`, f.env, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`DELETE FROM template_client_identities WHERE TemplateID=?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email/withTemplate", numeric, f.writer); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "Private") {
		t.Fatalf("missing identity returned %d", w.Code)
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatal("damaged mapping created an extra capture")
	}
}
