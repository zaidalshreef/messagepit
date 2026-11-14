package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
)

func removeTemplateClientIdentitySchema(t *testing.T) {
	t.Helper()
	for _, name := range []string{"insert_template_client_environment", "delete_template_client_environment", "insert_template_client_identity", "delete_template_client_identity", "reject_template_client_reference_insert", "reject_template_client_reference_update"} {
		if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER IF EXISTS %s`, tenant(name))); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		fmt.Sprintf(`DROP TABLE IF EXISTS %s`, tenant("template_client_identities")),
		fmt.Sprintf(`DROP TABLE IF EXISTS %s`, tenant("template_client_environments")),
		fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.35.0'`, tenant("schemas")),
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTemplateClientIdentityMigrationRollbackAndRetry(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "template-client-migration.db"))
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
				fmt.Sprintf(`INSERT INTO %s (ID, ProjectID, Name, Created) VALUES ('env-a', 'project', 'A', 1), ('env-b', 'project', 'B', 1), ('env-c', 'project', 'C', 1)`, tenant("project_environments")),
				fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES
					('template-1','env-a','Numeric','1','Hello','Body','',1,1,1),
					('template-2','env-a','Alias','welcome','Hello','Body','',1,1,1),
					('template-3','env-a','No reference','','Hello','Body','',1,1,1),
					('template-4','env-a','Large number','9007199254740992','Hello','Body','',1,1,1),
					('template-5','env-b','Other numeric','1','Hello','Body','',1,1,1)`, tenant("email_templates")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.35.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_template_client_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			for i := 1; i <= MaxEmailTemplates; i++ {
				reference := fmt.Sprintf("alias-%d", i)
				if i <= MaxEmailTemplates/2 {
					reference = strconv.Itoa(i)
				}
				query := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES (?, 'env-c', 'Synthetic', ?, 'Hello', 'Body', '', 1, 1, 1)`, tenant("email_templates"))
				if _, err := db.Exec(query, fmt.Sprintf("boundary-%03d", i), reference); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected marker failure")
			}
			var tables, marker int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN (?,?)`, tenant("template_client_identities"), tenant("template_client_environments")).Scan(&tables); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.35.0'`, tenant("schemas"))).Scan(&marker); err != nil || tables != 0 || marker != 0 {
				t.Fatal("failed migration left partial identity state")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_template_client_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry: %v", err)
			}
			query := fmt.Sprintf(`SELECT t.ID, t.Reference, i.ClientID FROM %s t JOIN %s i ON i.TemplateID=t.ID AND i.EnvironmentID=t.EnvironmentID WHERE t.EnvironmentID='env-a' ORDER BY t.ID`, tenant("email_templates"), tenant("template_client_identities"))
			rows, err := db.Query(query)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[int64]bool{}
			refs := map[string]string{}
			for rows.Next() {
				var id, reference string
				var number int64
				if err := rows.Scan(&id, &reference, &number); err != nil || number <= 0 || number > 9007199254740991 || number == 1 || seen[number] {
					t.Fatal("invalid, colliding or imprecise migrated client identity")
				}
				seen[number], refs[id] = true, reference
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			rows.Close()
			if len(seen) != 4 || refs["template-1"] != "1" || refs["template-2"] != "welcome" || refs["template-3"] != "" || refs["template-4"] != "9007199254740992" {
				t.Fatal("migration lost existing templates or references")
			}
			var servers int
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(DISTINCT ServerID) FROM %s WHERE EnvironmentID IN ('env-a','env-b') AND ServerID BETWEEN 1 AND 9007199254740991`, tenant("template_client_environments"))).Scan(&servers); err != nil || servers != 2 {
				t.Fatal("environments did not retain distinct safe server identities")
			}
			var count, conflicts int
			query = fmt.Sprintf(`SELECT COUNT(*), SUM(EXISTS(SELECT 1 FROM %s t WHERE t.EnvironmentID = i.EnvironmentID AND t.Reference = CAST(i.ClientID AS TEXT))) FROM %s i WHERE i.EnvironmentID='env-c'`, tenant("email_templates"), tenant("template_client_identities"))
			if err := db.QueryRow(query).Scan(&count, &conflicts); err != nil || count != MaxEmailTemplates || conflicts != 0 {
				t.Fatal("full environment did not receive distinct nonconflicting identities")
			}
			var stableBefore, stableAfter int64
			query = fmt.Sprintf(`SELECT ClientID FROM %s WHERE TemplateID = 'template-2'`, tenant("template_client_identities"))
			if err := db.QueryRow(query).Scan(&stableBefore); err != nil || dbApplySchemas() != nil || db.QueryRow(query).Scan(&stableAfter) != nil || stableAfter != stableBefore {
				t.Fatal("reopening changed the migrated identity")
			}
			if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE ID='template-1'`, tenant("email_templates"))); err != nil {
				t.Fatal(err)
			}
			query = fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES ('replacement','env-a','Replacement','1','Hello','Body','',1,1,1)`, tenant("email_templates"))
			if _, err := db.Exec(query); err == nil {
				t.Fatal("a skipped legacy number below the high-water mark was reused")
			}
		})
	}
}

func TestTemplateClientIdentityCreationAndConflicts(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "template-client.db"), "", false, true
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic client identity")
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
	var serverID, nextID int64
	if err := db.QueryRow(`SELECT ServerID, NextTemplateID FROM template_client_environments WHERE EnvironmentID=?`, env).Scan(&serverID, &nextID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM template_client_environments WHERE EnvironmentID=?`, env); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Missing mapping", Subject: "Hello", Text: "Body"}); err == nil {
		t.Fatal("template was created without an environment identity")
	}
	if _, err := db.Exec(`INSERT INTO template_client_environments (ServerID, EnvironmentID, NextTemplateID) VALUES (?,?,?)`, serverID, env, nextID); err != nil {
		t.Fatal(err)
	}
	first, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "First", Reference: "1", Subject: "Hello", Text: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Second", Reference: "welcome", Subject: "Hello", Text: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	identity := func(id string) int64 {
		t.Helper()
		var number int64
		if err := db.QueryRow(`SELECT ClientID FROM template_client_identities WHERE EnvironmentID=? AND TemplateID=?`, env, id).Scan(&number); err != nil {
			t.Fatal(err)
		}
		return number
	}
	firstID, secondID := identity(first.ID), identity(second.ID)
	if firstID <= 0 || secondID <= 0 || firstID == secondID || firstID == 1 || secondID == 1 {
		t.Fatal("identities collided with each other or the numeric reference")
	}
	conflict := strconv.FormatInt(firstID, 10)
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Conflict", Reference: conflict, Subject: "Hello", Text: "Body"}); !errors.Is(err, ErrEmailTemplateReference) {
		t.Fatalf("conflicting create returned %v", err)
	}
	if _, err := UpdateEmailTemplate(actor, env, second.ID, second.Revision, EmailTemplate{Name: second.Name, Reference: conflict, Subject: second.Subject, Text: second.Text}); !errors.Is(err, ErrEmailTemplateReference) {
		t.Fatalf("conflicting update returned %v", err)
	}
	current, err := GetEmailTemplateByReference(ctx, env, "1")
	if err != nil || current.ID != first.ID || identity(first.ID) != firstID || identity(second.ID) != secondID {
		t.Fatal("numeric reference or identity changed after conflicts")
	}
	updated, err := UpdateEmailTemplate(actor, env, second.ID, second.Revision, EmailTemplate{Name: second.Name, Reference: "renamed", Subject: second.Subject, Text: second.Text})
	if err != nil || updated.Reference != "renamed" || identity(second.ID) != secondID {
		t.Fatal("renaming an alias changed its client identity")
	}
	if _, err := db.Exec(`UPDATE email_templates SET Reference=? WHERE ID=?`, conflict, second.ID); err == nil {
		t.Fatal("direct update bypassed the identity conflict guard")
	}
	large, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Large reference", Reference: "9007199254740992", Subject: "Hello", Text: "Body"})
	if err != nil || identity(large.ID) > 9007199254740991 {
		t.Fatal("large legacy reference did not receive a safe client identity")
	}
	if resolved, err := GetEmailTemplateByReference(ctx, env, "9007199254740992"); err != nil || resolved.ID != large.ID {
		t.Fatal("large numeric reference stopped resolving")
	}
	other, err := CreateProjectEnvironment(ctx, project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	otherTemplate, err := CreateEmailTemplate(actor, other.ID, EmailTemplate{Name: "Other", Reference: conflict, Subject: "Hello", Text: "Body"})
	if err != nil {
		t.Fatalf("another environment could not use the same number: %v", err)
	}
	var servers int
	if err := db.QueryRow(`SELECT COUNT(DISTINCT ServerID) FROM template_client_environments WHERE EnvironmentID IN (?,?)`, env, other.ID).Scan(&servers); err != nil || servers != 2 {
		t.Fatal("environments do not have distinct client server identities")
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID=?`, other.ID); err != nil {
		t.Fatal(err)
	}
	var orphaned int
	if err := db.QueryRow(`SELECT COUNT(*) FROM template_client_environments WHERE EnvironmentID=?`, other.ID).Scan(&orphaned); err != nil || orphaned != 0 {
		t.Fatal("environment deletion left a client server identity")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM template_client_identities WHERE TemplateID=?`, otherTemplate.ID).Scan(&orphaned); err != nil || orphaned != 0 {
		t.Fatal("environment deletion left a client template identity")
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_template_client_identity BEFORE INSERT ON template_client_identities BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	var nextBefore, nextAfter int64
	if err := db.QueryRow(`SELECT NextTemplateID FROM template_client_environments WHERE EnvironmentID=?`, env).Scan(&nextBefore); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Retry", Subject: "Hello", Text: "Body"}); err == nil {
		t.Fatal("injected identity failure was ignored")
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_templates WHERE EnvironmentID=? AND Name='Retry'`, env).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("failed identity insertion left a template")
	}
	if err := db.QueryRow(`SELECT NextTemplateID FROM template_client_environments WHERE EnvironmentID=?`, env).Scan(&nextAfter); err != nil || nextAfter != nextBefore {
		t.Fatal("failed identity insertion advanced the counter")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_template_client_identity`); err != nil {
		t.Fatal(err)
	}
	retry, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Retry", Subject: "Hello", Text: "Body"})
	if err != nil || identity(retry.ID) <= secondID {
		t.Fatal("identity allocation did not recover")
	}
	retired := identity(retry.ID)
	if err := DeleteEmailTemplate(actor, env, retry.ID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM template_client_identities WHERE TemplateID=?`, retry.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("deletion left a live template identity")
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Retired ID", Reference: strconv.FormatInt(retired, 10), Subject: "Hello", Text: "Body"}); !errors.Is(err, ErrEmailTemplateReference) {
		t.Fatalf("retired identity was accepted as a new reference: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO email_templates (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES ('direct-retired', ?, 'Retired', ?, 'Hello', 'Body', '', 1, 1, 1)`, env, strconv.FormatInt(retired, 10)); err == nil {
		t.Fatal("direct insert reused a retired client identity")
	}
	if _, err := db.Exec(`UPDATE email_templates SET Reference=? WHERE ID=?`, strconv.FormatInt(retired, 10), second.ID); err == nil {
		t.Fatal("direct update reused a retired client identity")
	}
	unchanged, err := UpdateEmailTemplate(actor, env, first.ID, first.Revision, EmailTemplate{Name: first.Name, Reference: first.Reference, Subject: first.Subject, Text: "Updated"})
	if err != nil || unchanged.Reference != "1" || identity(first.ID) != firstID {
		t.Fatal("existing numeric reference could not be preserved on update")
	}
	own, err := UpdateEmailTemplate(actor, env, second.ID, updated.Revision, EmailTemplate{Name: second.Name, Reference: strconv.FormatInt(secondID, 10), Subject: second.Subject, Text: second.Text})
	if err != nil || own.Reference != strconv.FormatInt(secondID, 10) || identity(second.ID) != secondID {
		t.Fatal("template could not use its own issued numeric identity as reference")
	}
	if err := db.QueryRow(`SELECT NextTemplateID FROM template_client_environments WHERE EnvironmentID=?`, env).Scan(&nextBefore); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE template_client_environments SET NextTemplateID=9007199254740992 WHERE EnvironmentID=?`, env); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Exhausted", Subject: "Hello", Text: "Body"}); err == nil {
		t.Fatal("exhausted safe numeric range was accepted")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_templates WHERE EnvironmentID=? AND Name='Exhausted'`, env).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("exhausted allocation left a template")
	}
	if _, err := db.Exec(`UPDATE template_client_environments SET NextTemplateID=? WHERE EnvironmentID=?`, nextBefore, env); err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			_, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: fmt.Sprintf("Concurrent %d", i), Subject: "Hello", Text: "Body"})
			results <- err
		}(i)
	}
	wait.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent identity allocation: %v", err)
		}
	}
	var count, distinct int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT ClientID) FROM template_client_identities WHERE EnvironmentID=?`, env).Scan(&count, &distinct); err != nil || count != 11 || distinct != count {
		t.Fatal("concurrent creations did not receive distinct identities")
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if identity(first.ID) != firstID || identity(second.ID) != secondID {
		t.Fatal("client identities changed after reopening the database")
	}
}

func TestTemplateClientIdentityRollsBackWithRevokedWriter(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "template-client-revocation.db"), "", true, false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic revocation")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("environment missing")
	}
	env := envs[0].ID
	token, _, err := IssueServiceToken(ctx, env, "synthetic writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role})
	query := fmt.Sprintf(`CREATE TRIGGER revoke_during_template_identity AFTER INSERT ON template_client_identities BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '%s'; END`, token.ID)
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Denied", Subject: "Hello", Text: "Body"}); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("in-flight revocation returned %v", err)
	}
	var count, next int
	if err := db.QueryRow(`SELECT COUNT(*) FROM template_client_identities WHERE EnvironmentID=?`, env).Scan(&count); err != nil || count != 0 {
		t.Fatal("revoked creation left an identity")
	}
	if err := db.QueryRow(`SELECT NextTemplateID FROM template_client_environments WHERE EnvironmentID=?`, env).Scan(&next); err != nil || next != 1 {
		t.Fatal("revoked creation advanced the identity counter")
	}
	if _, err := ActiveServiceToken(ctx, token.ID); err != nil {
		t.Fatal("rollback did not restore credential state")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_during_template_identity`); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateEmailTemplate(actor, env, EmailTemplate{Name: "Recovered", Subject: "Hello", Text: "Body"}); err != nil {
		t.Fatalf("creation did not recover: %v", err)
	}
}
