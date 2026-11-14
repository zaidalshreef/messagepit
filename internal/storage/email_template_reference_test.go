package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestTemplateReferenceMigrationRollbackAndRetry(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			oldDB, oldDriver, oldTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "reference-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = oldDB, oldDriver, oldTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			removeEmailTemplateLayoutSchema(t)
			removeTemplateClientIdentitySchema(t)
			queries := []string{
				fmt.Sprintf(`DROP INDEX %s`, tenant("idx_email_templates_reference")),
				fmt.Sprintf(`ALTER TABLE %s DROP COLUMN Reference`, tenant("email_templates")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.19.0'`, tenant("schemas")),
				fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES ('d-00000000000000000000000000000000', 'env', 'Before', 'Hello', 'Body', '', 1, 1, 1)`, tenant("email_templates")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.19.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_reference_marker"), tenant("schemas")),
			}
			for _, query := range queries {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected marker failure")
			}
			var columns, indexes, markers int
			if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = 'Reference'`, tenant("email_templates")).Scan(&columns); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, tenant("idx_email_templates_reference")).Scan(&indexes); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version='4.19.0'`, tenant("schemas"))).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if columns != 0 || indexes != 0 || markers != 0 {
				t.Fatal("failed migration left partial changes")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_reference_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry: %v", err)
			}
			var name, reference string
			if err := db.QueryRow(fmt.Sprintf(`SELECT Name, Reference FROM %s WHERE EnvironmentID='env'`, tenant("email_templates"))).Scan(&name, &reference); err != nil || name != "Before" || reference != "" {
				t.Fatalf("existing template was not preserved: %v", err)
			}
		})
	}
}

func TestConcurrentTemplateReferencesAreUnique(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "reference-race.db"), "", false, true
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("environment missing")
	}
	env := environments[0].ID
	actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for _, name := range []string{"First", "Second"} {
		wait.Add(1)
		go func(name string) {
			defer wait.Done()
			_, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: name, Reference: "shared", Subject: "Hello", Text: "Body"})
			results <- err
		}(name)
	}
	wait.Wait()
	close(results)
	wins, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, ErrEmailTemplateReference):
			conflicts++
		default:
			t.Fatalf("concurrent create: %v", err)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("got %d wins and %d conflicts", wins, conflicts)
	}
	if _, err := GetEmailTemplateByReference(ctx, env, "shared"); err != nil {
		t.Fatalf("winner unavailable: %v", err)
	}
	if _, err := GetEmailTemplateByReference(ctx, "other-environment", "shared"); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatalf("reference crossed scope: %v", err)
	}
}
