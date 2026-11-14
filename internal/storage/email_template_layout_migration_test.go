package storage

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailLayoutMigrationRollbackAndLegacyPreservation(t *testing.T) {
	for _, prefix := range []string{"", "layout_test_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "layout-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			removeEmailTemplateLayoutSchema(t)
			_, has436Err := schemaScripts.ReadFile("schemas/4.36.0.sql")
			has436 := has436Err == nil
			if os.Getenv("MIM_DEVLAB_REQUIRE_LAYOUT_436") == "1" && !has436 {
				t.Fatal("integrated 4.36 migration is missing")
			}
			if has436 {
				for _, query := range []string{
					fmt.Sprintf(`ALTER TABLE %s DROP COLUMN DeclaredMediaContentTypes`, tenant("sms_mailbox")),
					fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.36.0'`, tenant("schemas")),
				} {
					if _, err := db.Exec(query); err != nil {
						t.Fatal(err)
					}
				}
				t.Log("testing the 4.35 to 4.36 to 4.37 upgrade")
			} else {
				t.Log("4.36 is absent from this isolated branch; testing 4.37 alone")
			}
			for _, query := range []string{
				fmt.Sprintf(`INSERT INTO %s (ID, ProjectID, Name, Created) VALUES ('legacy-env', 'project', 'Legacy', 1), ('other-env', 'project', 'Other', 1)`, tenant("project_environments")),
				fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES ('legacy-template', 'legacy-env', 'Welcome', 'welcome', 'Subject', 'Old text', '<p>Old</p>', 2, 1, 2)`, tenant("email_templates")),
				fmt.Sprintf(`INSERT INTO %s (TemplateID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated) VALUES ('legacy-template', 'legacy-env', 'Welcome', 'welcome', 'First subject', 'First text', '<p>First</p>', 1, 1, 1), ('legacy-template', 'legacy-env', 'Welcome', 'welcome', 'Subject', 'Old text', '<p>Old</p>', 2, 1, 2)`, tenant("email_template_revisions")),
				fmt.Sprintf(`INSERT INTO %s (ID, FromNumber, ToNumber, Body, Created, MediaURLs) VALUES ('legacy-sms', 'a', 'b', 'SMS body', 1, '["https://example.test/old"]')`, tenant("sms_mailbox")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.37.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_layout_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			var clientIDBefore int64
			if err := db.QueryRow(fmt.Sprintf(`SELECT ClientID FROM %s WHERE TemplateID='legacy-template'`, tenant("template_client_identities"))).Scan(&clientIDBefore); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected marker failure")
			}
			for _, item := range []struct{ table, column string }{
				{"email_templates", "Kind"}, {"email_templates", "LayoutID"},
				{"email_template_revisions", "Kind"}, {"email_template_revisions", "LayoutID"}, {"email_template_revisions", "LayoutText"}, {"email_template_revisions", "LayoutHTML"},
			} {
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, tenant(item.table), item.column).Scan(&count); err != nil || count != 0 {
					t.Fatalf("failed migration left column %s.%s: %v", item.table, item.column, err)
				}
			}
			var marker, layoutTriggers int
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.37.0'`, tenant("schemas"))).Scan(&marker); err != nil || marker != 0 {
				t.Fatal("failed layout migration left a marker")
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name IN (?,?,?)`, tenant("validate_email_layout_insert"), tenant("validate_email_layout_update"), tenant("protect_used_email_layout")).Scan(&layoutTriggers); err != nil || layoutTriggers != 0 {
				t.Fatal("failed migration left layout triggers")
			}
			if has436 {
				var col436, marker436 int
				if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name='DeclaredMediaContentTypes'`, tenant("sms_mailbox")).Scan(&col436); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version='4.36.0'`, tenant("schemas"))).Scan(&marker436); err != nil || col436 != 1 || marker436 != 1 {
					t.Fatal("4.36 did not commit before the failed 4.37")
				}
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_layout_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version='4.37.0'`, tenant("schemas"))).Scan(&marker); err != nil || marker != 1 {
				t.Fatal("successful migration did not record 4.37")
			}
			if has436 {
				var declarations string
				if err := db.QueryRow(fmt.Sprintf(`SELECT DeclaredMediaContentTypes FROM %s WHERE ID='legacy-sms'`, tenant("sms_mailbox"))).Scan(&declarations); err != nil || declarations != "[]" {
					t.Fatal("4.36 default changed the legacy SMS")
				}
			}
			var kind, layoutID, text, html string
			query := fmt.Sprintf(`SELECT Kind, LayoutID, TextBody, HTMLBody FROM %s WHERE ID='legacy-template'`, tenant("email_templates"))
			if err := db.QueryRow(query).Scan(&kind, &layoutID, &text, &html); err != nil || kind != "Standard" || layoutID != "" || text != "Old text" || html != "<p>Old</p>" {
				t.Fatalf("legacy template changed: %v", err)
			}
			var revisions, defaults int
			query = fmt.Sprintf(`SELECT COUNT(*), SUM(CASE WHEN Kind='Standard' AND LayoutID='' AND LayoutText='' AND LayoutHTML='' THEN 1 ELSE 0 END) FROM %s WHERE TemplateID='legacy-template'`, tenant("email_template_revisions"))
			if err := db.QueryRow(query).Scan(&revisions, &defaults); err != nil || revisions != 2 || defaults != 2 {
				t.Fatal("legacy revisions were lost or changed")
			}
			query = fmt.Sprintf(`SELECT TextBody FROM %s WHERE TemplateID='legacy-template' AND Revision=1`, tenant("email_template_revisions"))
			if err := db.QueryRow(query).Scan(&text); err != nil || text != "First text" {
				t.Fatal("legacy historical content changed")
			}
			var clientIDAfter int64
			if err := db.QueryRow(fmt.Sprintf(`SELECT ClientID FROM %s WHERE TemplateID='legacy-template'`, tenant("template_client_identities"))).Scan(&clientIDAfter); err != nil || clientIDAfter != clientIDBefore {
				t.Fatal("client identity changed during upgrade")
			}
			var smsBody, media string
			if err := db.QueryRow(fmt.Sprintf(`SELECT Body, MediaURLs FROM %s WHERE ID='legacy-sms'`, tenant("sms_mailbox"))).Scan(&smsBody, &media); err != nil || smsBody != "SMS body" || media != `["https://example.test/old"]` {
				t.Fatal("legacy SMS changed during upgrade")
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("idempotent migration rerun failed: %v", err)
			}
			assertEmailLayoutConstraints(t)
		})
	}
}

// removeEmailTemplateLayoutSchema rewinds the latest migration when an older
// migration fixture rebuilds tables. This mirrors the real upgrade order.
func removeEmailTemplateLayoutSchema(t *testing.T) {
	t.Helper()
	for _, name := range []string{"validate_email_layout_insert", "validate_email_layout_update", "protect_used_email_layout"} {
		if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant(name))); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct{ table, column string }{
		{"email_templates", "Kind"}, {"email_templates", "LayoutID"},
		{"email_template_revisions", "Kind"}, {"email_template_revisions", "LayoutID"}, {"email_template_revisions", "LayoutText"}, {"email_template_revisions", "LayoutHTML"},
	} {
		if _, err := db.Exec(fmt.Sprintf(`ALTER TABLE %s DROP COLUMN %s`, tenant(item.table), item.column)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.37.0'`, tenant("schemas"))); err != nil {
		t.Fatal(err)
	}
}

func assertEmailLayoutConstraints(t *testing.T) {
	t.Helper()
	templates := tenant("email_templates")
	insert := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID) VALUES (?, ?, ?, ?, '', 'Layout content', '', 1, 1, 1, ?, ?)`, templates)
	if _, err := db.Exec(insert, "layout-a", "legacy-env", "Layout", "layout-a", "Layout", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET LayoutID='layout-a' WHERE ID='legacy-template'`, templates)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, query string
		args        []any
	}{
		{"cross environment", insert, []any{"cross", "other-env", "Cross", "cross", "Standard", "layout-a"}},
		{"nested layout", insert, []any{"nested", "legacy-env", "Nested", "nested", "Layout", "layout-a"}},
		{"unknown kind", insert, []any{"unknown", "legacy-env", "Unknown", "unknown", "Other", ""}},
		{"change kind", fmt.Sprintf(`UPDATE %s SET Kind='Standard' WHERE ID='layout-a'`, templates), nil},
		{"move environment", fmt.Sprintf(`UPDATE %s SET EnvironmentID='other-env' WHERE ID='legacy-template'`, templates), nil},
		{"delete used layout", fmt.Sprintf(`DELETE FROM %s WHERE ID='layout-a'`, templates), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(tc.query, tc.args...); err == nil {
				t.Fatal("invalid layout operation succeeded")
			}
		})
	}
	if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE ID='legacy-env'`, tenant("project_environments"))); err != nil {
		t.Fatalf("environment cleanup failed: %v", err)
	}
	var templatesRemaining, revisionsRemaining, identitiesRemaining int
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE EnvironmentID='legacy-env'`, templates)).Scan(&templatesRemaining); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE EnvironmentID='legacy-env'`, tenant("email_template_revisions"))).Scan(&revisionsRemaining); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE EnvironmentID='legacy-env'`, tenant("template_client_identities"))).Scan(&identitiesRemaining); err != nil {
		t.Fatal(err)
	}
	if templatesRemaining != 0 || revisionsRemaining != 0 || identitiesRemaining != 0 {
		t.Fatal("environment cleanup left templates, history or identities")
	}
}

func TestRqliteSkipsLayoutMigrationAndRetainsStandaloneSMS(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_LAYOUT_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use an isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("layout_boundary_rqlite")
	defer Close()
	for _, version := range []string{"4.18.0", "4.30.0", "4.35.0", "4.37.0"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM layout_boundary_rqlite_schemas WHERE Version = ?`, version).Scan(&count); err != nil || count != 0 {
			t.Fatalf("workspace migration %s ran on rqlite: %v", version, err)
		}
	}
	var marker436, column436, templateTables int
	if err := db.QueryRow(`SELECT COUNT(*) FROM layout_boundary_rqlite_schemas WHERE Version = '4.36.0'`).Scan(&marker436); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('layout_boundary_rqlite_sms_mailbox') WHERE name = 'DeclaredMediaContentTypes'`).Scan(&column436); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('layout_boundary_rqlite_email_templates','layout_boundary_rqlite_email_template_revisions')`).Scan(&templateTables); err != nil {
		t.Fatal(err)
	}
	if marker436 != 1 || column436 != 1 || templateTables != 0 {
		t.Fatal("rqlite did not retain the standalone 4.36 and workspace boundaries")
	}
	id, err := StoreSMS("sender", "recipient", "preserved standalone SMS", "ACsynthetic")
	if err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatalf("standalone rqlite restart failed: %v", err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Body != "preserved standalone SMS" {
		t.Fatalf("standalone rqlite SMS did not survive: %v", err)
	}
	for _, mode := range []string{"open", "local"} {
		config.OpenWorkspace, config.LocalAuth = mode == "open", mode == "local"
		if err := config.VerifySharedDatabase(); err == nil {
			t.Fatalf("rqlite unexpectedly accepted %s workspace", mode)
		}
	}
}
