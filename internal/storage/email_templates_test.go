package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEmailTemplateMigrationRollbackAndRetry(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "template-migration.db"))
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
				fmt.Sprintf(`INSERT INTO %s (ID, Name, Created) VALUES ('existing', 'Preserve', 1)`, tenant("team_groups")),
				fmt.Sprintf(`DROP TRIGGER %s`, tenant("delete_email_template_revisions")),
				fmt.Sprintf(`DROP TABLE %s`, tenant("email_template_revisions")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.30.0'`, tenant("schemas")),
				fmt.Sprintf(`DROP TRIGGER %s`, tenant("delete_environment_email_templates")),
				fmt.Sprintf(`DROP TABLE %s`, tenant("email_templates")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.18.0'`, tenant("schemas")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.19.0'`, tenant("schemas")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.18.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_template_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected failure")
			}
			var tables, markers int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, tenant("email_templates")).Scan(&tables); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.18.0'`, tenant("schemas"))).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if tables != 0 || markers != 0 {
				t.Fatal("failed migration left a table or version marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_template_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			var name string
			if err := db.QueryRow(fmt.Sprintf(`SELECT Name FROM %s WHERE ID = 'existing'`, tenant("team_groups"))).Scan(&name); err != nil || name != "Preserve" {
				t.Fatal("existing data changed during migration")
			}
		})
	}
}

func TestEmailTemplatePersistenceConcurrencyAndRevocation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "templates.db"), "", true, false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic templates")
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
	token, _, err := IssueServiceToken(ctx, env, "synthetic", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role})
	input := EmailTemplate{Name: "Synthetic", Reference: "original", Subject: "Hello {{name}}", Text: "Initial"}
	item, err := CreateEmailTemplate(actor, env, input)
	if err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_during_template AFTER UPDATE ON email_templates BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '%s'; END`, token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	input.Text = "Rejected"
	input.Reference = "rejected"
	if _, err := UpdateEmailTemplate(actor, env, item.ID, 1, input); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("in-flight revocation returned %v", err)
	}
	current, err := GetEmailTemplate(ctx, env, item.ID)
	if err != nil || current.Revision != 1 || current.Text != "Initial" || current.Reference != "original" {
		t.Fatal("revoked update was not rolled back")
	}
	versions, err := ListEmailTemplateRevisions(ctx, env, item.ID)
	if err != nil || len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatal("revoked update left a history entry")
	}
	if _, err := ActiveServiceToken(ctx, token.ID); err != nil {
		t.Fatal("rollback did not restore credential state")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_during_template`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, body := range []string{"First", "Second"} {
		wg.Add(1)
		go func(body string) {
			defer wg.Done()
			next := input
			next.Text = body
			_, err := UpdateEmailTemplate(actor, env, item.ID, 1, next)
			results <- err
		}(body)
	}
	wg.Wait()
	close(results)
	winners, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, ErrEmailTemplateChanged):
			conflicts++
		default:
			t.Fatalf("concurrent update: %v", err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatal("concurrent editors did not produce one winner")
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	current, err = GetEmailTemplate(ctx, env, item.ID)
	if err != nil || current.Revision != 2 || (current.Text != "First" && current.Text != "Second") {
		t.Fatal("saved template did not survive restart")
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, env); err != nil {
		t.Fatal(err)
	}
	if _, err := GetEmailTemplate(ctx, env, item.ID); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatal("environment deletion did not remove its template")
	}
}

func TestEmailTemplateLimitAndRecovery(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "template-limit.db"), "", false, true
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic template limit")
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
	actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	var first EmailTemplate
	for i := 0; i < MaxEmailTemplates; i++ {
		item, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: fmt.Sprintf("Template %03d", i), Subject: "Synthetic", Text: "Hello"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = item
		}
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Too many", Subject: "Synthetic", Text: "Hello"}); !errors.Is(err, ErrEmailTemplateLimit) {
		t.Fatal("template limit was not enforced")
	}
	if err := DeleteEmailTemplate(actor, env, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Recovered", Subject: "Synthetic", Text: "Hello"}); err != nil {
		t.Fatal("creation did not recover after deleting a template")
	}
	items, err := ListEmailTemplates(ctx, env)
	if err != nil || len(items) != MaxEmailTemplates {
		t.Fatal("template limit recovery produced wrong count")
	}
}
