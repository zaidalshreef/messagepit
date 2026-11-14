package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEmailTemplateHistoryMigrationRollbackAndBackfill(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "history-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			removeEmailTemplateLayoutSchema(t)
			removeTemplateClientIdentitySchema(t)
			for _, query := range []string{
				fmt.Sprintf(`DROP TRIGGER %s`, tenant("delete_email_template_revisions")),
				fmt.Sprintf(`DROP TABLE %s`, tenant("email_template_revisions")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.30.0'`, tenant("schemas")),
				fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES ('existing', 'env', 'Welcome', 'welcome', 'Hello', 'Saved', '', 7, 1, 2)`, tenant("email_templates")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.30.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_history_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected failure")
			}
			var tables, markers int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, tenant("email_template_revisions")).Scan(&tables); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.30.0'`, tenant("schemas"))).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if tables != 0 || markers != 0 {
				t.Fatal("failed migration left history or marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_history_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("retry: %v", err)
			}
			item, err := GetEmailTemplateRevision(context.Background(), "env", "existing", 7)
			if err != nil || item.Text != "Saved" || item.Reference != "welcome" {
				t.Fatalf("backfill: %+v, %v", item, err)
			}
			if _, err := GetEmailTemplateRevision(context.Background(), "env", "existing", 6); !errors.Is(err, ErrEmailTemplateNotFound) {
				t.Fatalf("invented older version: %v", err)
			}
		})
	}
}

func TestEmailTemplateRevisionHistory(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "history.db"), "", false, true
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic history")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("environment missing")
	}
	env := envs[0].ID
	ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	input := EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "First"}
	item, err := CreateEmailTemplate(ctx, env, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Text = "Second"
	input.Reference = "welcome-v2"
	item, err = UpdateEmailTemplate(ctx, env, item.ID, item.Revision, input)
	if err != nil {
		t.Fatal(err)
	}
	versions, err := ListEmailTemplateRevisions(ctx, env, item.ID)
	if err != nil || len(versions) != 2 || versions[0].Revision != 2 || versions[1].Revision != 1 {
		t.Fatalf("unexpected history: %+v, %v", versions, err)
	}
	first, err := GetEmailTemplateRevision(ctx, env, item.ID, 1)
	if err != nil || first.Text != "First" || first.Reference != "welcome" {
		t.Fatalf("first version: %+v, %v", first, err)
	}
	if _, err := GetEmailTemplateRevision(ctx, "other", item.ID, 1); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatalf("cross-environment read: %v", err)
	}
	if _, err := ListEmailTemplateRevisions(ctx, "other", item.ID); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatalf("cross-environment list: %v", err)
	}
	if _, err := UpdateEmailTemplate(ctx, env, item.ID, 1, first); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("stale restore: %v", err)
	}
	other, err := CreateEmailTemplate(ctx, env, EmailTemplate{Name: "Other", Reference: "welcome", Subject: "Subject", Text: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateEmailTemplate(ctx, env, item.ID, item.Revision, first); !errors.Is(err, ErrEmailTemplateReference) {
		t.Fatalf("reference conflict: %v", err)
	}
	if err := DeleteEmailTemplate(ctx, env, other.ID); err != nil {
		t.Fatal(err)
	}
	item, err = UpdateEmailTemplate(ctx, env, item.ID, item.Revision, first)
	if err != nil || item.Revision != 3 || item.Text != "First" {
		t.Fatalf("restore: %+v, %v", item, err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_history BEFORE INSERT ON email_template_revisions BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	input.Text = "Must roll back"
	if _, err := UpdateEmailTemplate(ctx, env, item.ID, item.Revision, input); err == nil {
		t.Fatal("history insertion failure was accepted")
	}
	if _, err := CreateEmailTemplate(ctx, env, EmailTemplate{Name: "Rejected", Subject: "Subject", Text: "No history"}); err == nil {
		t.Fatal("create accepted history failure")
	}
	all, err := ListEmailTemplates(ctx, env)
	if err != nil || len(all) != 1 {
		t.Fatal("failed history insertion did not roll back create")
	}
	current, err := GetEmailTemplate(ctx, env, item.ID)
	if err != nil || current.Revision != 3 || current.Text != "First" {
		t.Fatal("failed history insertion did not roll back template")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_history`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxEmailTemplateRevisions; i++ {
		input.Text = fmt.Sprintf("Version %d", i)
		item, err = UpdateEmailTemplate(ctx, env, item.ID, item.Revision, input)
		if err != nil {
			t.Fatal(err)
		}
	}
	versions, err = ListEmailTemplateRevisions(ctx, env, item.ID)
	if err != nil || len(versions) != MaxEmailTemplateRevisions || versions[0].Revision != item.Revision {
		t.Fatalf("retention: %+v, %v", versions, err)
	}
	if _, err := GetEmailTemplateRevision(ctx, env, item.ID, 1); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatalf("old version retained: %v", err)
	}
	if err := DeleteEmailTemplate(ctx, env, item.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_template_revisions WHERE TemplateID = ?`, item.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("history not deleted: %d, %v", count, err)
	}
	item, err = CreateEmailTemplate(ctx, env, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, env); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_template_revisions WHERE TemplateID = ?`, item.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("environment history not deleted: %d, %v", count, err)
	}
}
