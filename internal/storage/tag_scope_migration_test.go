package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestTagScopeMigrationPreservesLinksAndRollsBack(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "tags-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			tags, links, ownership, versions := tenant("tags"), tenant("message_tags"), tenant("message_ownership"), tenant("schemas")
			var columns int
			if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = 'EnvironmentID'`, tags).Scan(&columns); err != nil || columns != 1 {
				t.Fatal("tag scope migration is missing")
			}
			for _, query := range []string{
				fmt.Sprintf(`DROP INDEX %s`, tenant("idx_tag_legacy_exact")),
				fmt.Sprintf(`DROP INDEX %s`, tenant("idx_tag_environment_name")),
				fmt.Sprintf(`ALTER TABLE %s DROP COLUMN EnvironmentID`, tags),
				fmt.Sprintf(`CREATE UNIQUE INDEX %s ON %s (Name)`, tenant("idx_tag_name"), tags),
				fmt.Sprintf(`DELETE FROM %s WHERE Version IN ('4.15.0', '4.16.0', '4.17.0')`, versions),
				fmt.Sprintf(`INSERT INTO %s (Name) VALUES ('Existing')`, tags),
				fmt.Sprintf(`INSERT INTO %s (ID, TagID) SELECT 'legacy', ID FROM %s WHERE Name = 'Existing'`, links, tags),
				fmt.Sprintf(`INSERT INTO %s (ID, TagID) SELECT 'owned-a', ID FROM %s WHERE Name = 'Existing'`, links, tags),
				fmt.Sprintf(`INSERT INTO %s (ID, TagID) SELECT 'owned-b', ID FROM %s WHERE Name = 'Existing'`, links, tags),
				fmt.Sprintf(`INSERT INTO %s (ID, TagID) VALUES ('orphan', 999999)`, links),
				fmt.Sprintf(`INSERT INTO %s (Kind, RecordID, EnvironmentID) VALUES ('email','owned-a','env-a'),('email','owned-b','env-b')`, ownership),
				fmt.Sprintf(`CREATE TRIGGER %sreject_tag_scope_marker BEFORE INSERT ON %s WHEN NEW.Version = '4.16.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, prefix, versions),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted the injected marker failure")
			}
			var count int
			if err := db.QueryRow(fmt.Sprintf(`SELECT count(DISTINCT TagID) FROM %s WHERE ID IN ('legacy','owned-a','owned-b')`, links)).Scan(&count); err != nil || count != 1 {
				t.Fatal("failed migration changed existing links")
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %s WHERE Version = '4.16.0'`, versions)).Scan(&count); err != nil || count != 0 {
				t.Fatal("failed migration left a marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %sreject_tag_scope_marker`, prefix)); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			rows, err := db.Query(fmt.Sprintf(`SELECT m.ID, t.Name, t.EnvironmentID FROM %s m JOIN %s t ON t.ID = m.TagID WHERE m.ID IN ('legacy','owned-a','owned-b') ORDER BY m.ID`, links, tags))
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"legacy": "", "owned-a": "env-a", "owned-b": "env-b"}
			seen := map[string]bool{}
			for rows.Next() {
				var id, name, scope string
				if err := rows.Scan(&id, &name, &scope); err != nil || name != "Existing" || scope != want[id] {
					t.Fatalf("migrated link differs: %v", err)
				}
				seen[id] = true
			}
			if err := rows.Close(); err != nil || len(seen) != 3 {
				t.Fatal("migration lost existing tag links")
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT TagID FROM %s WHERE ID = 'orphan'`, links)).Scan(&count); err != nil || count != 999999 {
				t.Fatal("migration changed an unreadable orphan")
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("repeated migration failed: %v", err)
			}
		})
	}
}
