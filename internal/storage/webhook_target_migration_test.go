package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestWebhookTargetMigrationRollbackAndRetry(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "target-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			requests, versions := tenant("webhook_requests"), tenant("schemas")
			for _, query := range []string{
				fmt.Sprintf(`ALTER TABLE %s DROP COLUMN Authority`, requests),
				fmt.Sprintf(`ALTER TABLE %s DROP COLUMN EscapedPath`, requests),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.44.0'`, versions),
				fmt.Sprintf(`INSERT INTO %s (ID, Method, Path, Query, Headers, Body, BodySize, ContentType, SourceIP, Read, Created, Snippet) VALUES ('old', 'POST', '/original', 'a=1', '{}', 'preserve', 8, 'text/plain', '', 0, 1, 'preserve')`, requests),
				fmt.Sprintf(`CREATE TRIGGER %sreject_target_marker BEFORE INSERT ON %s WHEN NEW.Version = '4.44.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, prefix, versions),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted a rejected marker")
			}
			var columns, markers int
			if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name IN ('Authority', 'EscapedPath')`, requests).Scan(&columns); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %s WHERE Version = '4.44.0'`, versions)).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if columns != 0 || markers != 0 {
				t.Fatal("failed migration left a column or marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %sreject_target_marker`, prefix)); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			old, err := GetWebhook("old")
			if err != nil || old.Path != "/original" || old.Query != "a=1" || old.Body != "preserve" || old.Authority != "" || old.EscapedPath != "" {
				t.Fatalf("legacy request changed or acquired invented target metadata: %v", err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("repeated migration failed: %v", err)
			}
		})
	}
}
