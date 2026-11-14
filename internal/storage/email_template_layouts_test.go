package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEmailLayoutsScopedRevisionsAndRecovery(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "layouts.db"), "", false, true
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	group, err := CreateGroup(ctx, "Layouts")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"First", "Other"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("missing environment")
		}
		envs = append(envs, items[0].ID)
	}
	layoutInput := EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Old {{{ @content }}}"}
	layout, err := CreateEmailTemplate(ctx, envs[0], layoutInput)
	if err != nil {
		t.Fatal(err)
	}
	// The no-op update must acquire a real SQLite writer lock before lookup;
	// otherwise a concurrent credential or layout change can race the recheck.
	other, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := lockEmailTemplateWrite(ctx, tx); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := other.Exec(`UPDATE email_templates SET Name=Name WHERE ID=?`, layout.ID); err == nil {
		_ = tx.Rollback()
		t.Fatal("template no-op did not acquire the SQLite writer lock")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(`UPDATE email_templates SET Name=Name WHERE ID=?`, layout.ID); err != nil {
		t.Fatalf("writer did not recover after lock release: %v", err)
	}
	input := EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "{{name}}", LayoutID: layout.ID}
	if _, err := CreateEmailTemplate(ctx, envs[1], input); !errors.Is(err, ErrEmailTemplateLayout) {
		t.Fatalf("cross-environment layout: %v", err)
	}
	standard, err := CreateEmailTemplate(ctx, envs[0], input)
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailTemplate(ctx, envs[0], layout.ID); !errors.Is(err, ErrEmailLayoutInUse) {
		t.Fatalf("used layout deletion: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM email_templates WHERE ID = ?`, layout.ID); err == nil {
		t.Fatal("direct delete orphaned a layout")
	}
	if _, err := CreateEmailTemplate(ctx, envs[0], EmailTemplate{Name: "Nested", Reference: "nested", Kind: "Layout", LayoutID: layout.ID, Text: "{{{ @content }}}"}); !errors.Is(err, ErrInvalidEmailTemplate) {
		t.Fatalf("recursive layout: %v", err)
	}
	if _, err := ResolveEmailTemplateLayout(ctx, envs[0], layout); !errors.Is(err, ErrInvalidEmailTemplate) {
		t.Fatalf("layout sent directly: %v", err)
	}
	layoutInput.Text = "New {{{ @content }}}"
	layout, err = UpdateEmailTemplate(ctx, envs[0], layout.ID, layout.Revision, layoutInput)
	if err != nil {
		t.Fatal(err)
	}
	currentLayout, err := ResolveEmailTemplateLayout(ctx, envs[0], standard)
	if err != nil {
		t.Fatal(err)
	}
	current, err := mailtemplate.RenderWithLayout(standard.Definition(), currentLayout, json.RawMessage(`{"name":"Ali"}`))
	if err != nil || current.Text != "New Ali" {
		t.Fatalf("current layout: %#v, %v", current, err)
	}
	for i := 0; i < MaxEmailTemplateRevisions+2; i++ {
		layoutInput.Text = fmt.Sprintf("Layout %d {{{ @content }}}", i)
		layout, err = UpdateEmailTemplate(ctx, envs[0], layout.ID, layout.Revision, layoutInput)
		if err != nil {
			t.Fatal(err)
		}
	}
	historical, err := GetEmailTemplateRevision(ctx, envs[0], standard.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ResolveEmailTemplateLayout(ctx, envs[0], historical)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveEmailTemplateLayout(ctx, envs[1], historical); !errors.Is(err, ErrEmailTemplateLayout) {
		t.Fatalf("historical snapshot crossed environments: %v", err)
	}
	rendered, err := mailtemplate.RenderWithLayout(historical.Definition(), snapshot, json.RawMessage(`{"name":"Ali"}`))
	if err != nil || rendered.Text != "Old Ali" {
		t.Fatalf("historical layout: %#v, %v", rendered, err)
	}
	input.LayoutID = ""
	standard, err = UpdateEmailTemplate(ctx, envs[0], standard.ID, standard.Revision, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailTemplate(ctx, envs[0], layout.ID); err != nil {
		t.Fatalf("detached layout deletion: %v", err)
	}
	snapshot, err = ResolveEmailTemplateLayout(ctx, envs[0], historical)
	if err != nil || snapshot.Text != "Old {{{ @content }}}" {
		t.Fatal("deleted layout lost historical snapshot")
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, envs[0]); err != nil {
		t.Fatalf("environment cleanup: %v", err)
	}
}
