package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestLiteralLegacyTagMigrationAndRecovery(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "tag-identity.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			tags, links, versions := tenant("tags"), tenant("message_tags"), tenant("schemas")
			for _, query := range []string{
				fmt.Sprintf(`DROP INDEX %s`, tenant("idx_tag_legacy_exact")),
				fmt.Sprintf(`CREATE UNIQUE INDEX %s ON %s (Name COLLATE NOCASE) WHERE EnvironmentID = ''`, tenant("idx_tag_legacy_name"), tags),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.17.0'`, versions),
				fmt.Sprintf(`INSERT INTO %s (Name, EnvironmentID) VALUES ('Existing', '')`, tags),
				fmt.Sprintf(`INSERT INTO %s (ID, TagID) SELECT 'legacy', ID FROM %s WHERE Name = 'Existing'`, links, tags),
				fmt.Sprintf(`CREATE TRIGGER %sreject_tag_identity_marker BEFORE INSERT ON %s WHEN NEW.Version = '4.17.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, prefix, versions),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted a rejected marker")
			}
			var oldIndex, newIndex, markers, linksCount int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, tenant("idx_tag_legacy_name")).Scan(&oldIndex); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, tenant("idx_tag_legacy_exact")).Scan(&newIndex); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + versions + ` WHERE Version = '4.17.0'`).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + links + ` WHERE ID = 'legacy'`).Scan(&linksCount); err != nil {
				t.Fatal(err)
			}
			if oldIndex != 1 || newIndex != 0 || markers != 0 || linksCount != 1 {
				t.Fatal("failed migration changed the index, marker, or link")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %sreject_tag_identity_marker`, prefix)); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			if _, err := db.Exec(`INSERT INTO ` + tags + ` (Name, EnvironmentID) VALUES ('existing', '')`); err != nil {
				t.Fatal("exact tag names cannot coexist")
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + links + ` AS m JOIN ` + tags + ` AS t ON t.ID=m.TagID WHERE m.ID='legacy' AND t.Name='Existing' COLLATE BINARY`).Scan(&linksCount); err != nil || linksCount != 1 {
				t.Fatal("migration changed the existing tag link")
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("repeated migration failed: %v", err)
			}
		})
	}
}
