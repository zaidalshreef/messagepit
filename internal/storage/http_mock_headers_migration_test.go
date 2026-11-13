package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestHTTPMockHeadersMigrationRollsBackAndPreservesRules(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "mock-headers-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			rules, versions := tenant("http_mock_rules"), tenant("schemas")
			var columns int
			if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = 'Headers'`, rules).Scan(&columns); err != nil || columns != 1 {
				t.Fatal("response-header migration is missing")
			}
			for _, query := range []string{
				fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Method, Path, Status, ContentType, Body, Created) VALUES ('rule-1', 'env-1', 'GET', '/synthetic', 200, 'text/plain', 'preserve', 123)`, rules),
				fmt.Sprintf(`ALTER TABLE %s DROP COLUMN Headers`, rules),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.14.0'`, versions),
				fmt.Sprintf(`CREATE TRIGGER %sreject_header_marker BEFORE INSERT ON %s WHEN NEW.Version = '4.14.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, prefix, versions),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted an injected marker failure")
			}
			if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = 'Headers'`, rules).Scan(&columns); err != nil || columns != 0 {
				t.Fatal("failed migration left the new column")
			}
			var count int
			if err := db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %s WHERE Version = '4.14.0'`, versions)).Scan(&count); err != nil || count != 0 {
				t.Fatal("failed migration left a marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %sreject_header_marker`, prefix)); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			var body, headers string
			if err := db.QueryRow(fmt.Sprintf(`SELECT Body, Headers FROM %s WHERE ID = 'rule-1'`, rules)).Scan(&body, &headers); err != nil || body != "preserve" || headers != "[]" {
				t.Fatalf("existing rule changed after migration: %v", err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("repeated migration failed: %v", err)
			}
		})
	}
}
