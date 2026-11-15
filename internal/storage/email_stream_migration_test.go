package storage

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailStreamMigrationRollbackRetryAndEnvironmentLifecycle(t *testing.T) {
	for _, tc := range []struct{ name, tenant string }{{"default", ""}, {"prefixed", "stream_upgrade_"}} {
		t.Run(tc.name, func(t *testing.T) {
			oldDB, oldDriver, oldTenant := db, sqlDriver, config.TenantID
			oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
			config.TenantID, sqlDriver = tc.tenant, "sqlite"
			config.LocalAuth, config.OpenWorkspace = false, true
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "stream-upgrade.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() {
				_ = db.Close()
				db, sqlDriver, config.TenantID = oldDB, oldDriver, oldTenant
				config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
			}()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			// Restore the pre-4.41 schema before introducing existing user data.
			for _, query := range []string{
				fmt.Sprintf(`DROP TRIGGER %s`, tenant("insert_default_email_stream")),
				fmt.Sprintf(`DROP TRIGGER %s`, tenant("delete_environment_email_streams")),
				fmt.Sprintf(`DROP TABLE %s`, tenant("email_stream_suppressions")),
				fmt.Sprintf(`DROP TABLE %s`, tenant("email_streams")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version IN ('4.41.0', '4.43.0')`, tenant("schemas")),
				fmt.Sprintf(`INSERT INTO %s (ID, ProjectID, Name, Created) VALUES ('old-env', '__messagepit_legacy_project__', 'Old', 1234), ('other-env', '__messagepit_legacy_project__', 'Other', 5678)`, tenant("project_environments")),
				fmt.Sprintf(`INSERT INTO %s (EnvironmentID, AddressKey, Email, Created) VALUES ('old-env', 'old@example.test', 'old@example.test', 222), ('other-env', 'other@example.test', 'other@example.test', 333)`, tenant("email_suppressions")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.41.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_stream_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			assertLegacy := func() {
				t.Helper()
				var name, email string
				var created, suppressedAt int64
				query := fmt.Sprintf(`SELECT e.Name, e.Created, s.Email, s.Created FROM %s e JOIN %s s ON s.EnvironmentID = e.ID WHERE e.ID = 'old-env' AND s.AddressKey = 'old@example.test'`, tenant("project_environments"), tenant("email_suppressions"))
				if err := db.QueryRow(query).Scan(&name, &created, &email, &suppressedAt); err != nil || name != "Old" || created != 1234 || email != "old@example.test" || suppressedAt != 222 {
					t.Fatalf("existing environment or suppression changed: %v", err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted a rejected marker")
			}
			var tables, triggers, markers int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN (?, ?)`, tenant("email_streams"), tenant("email_stream_suppressions")).Scan(&tables); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN (?, ?)`, tenant("insert_default_email_stream"), tenant("delete_environment_email_streams")).Scan(&triggers); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.41.0'`, tenant("schemas"))).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if tables != 0 || triggers != 0 || markers != 0 {
				t.Fatal("failed migration left tables, triggers or a marker")
			}
			assertLegacy()
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_stream_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			assertLegacy()
			ctx := context.Background()
			streams, err := ListEmailStreams(ctx, "old-env")
			if err != nil || len(streams) != 1 || streams[0].ID != DefaultEmailStream || streams[0].Name != "Default" || streams[0].Description != "" || streams[0].Revision != 1 || streams[0].Archived || streams[0].Created.UnixMilli() != 1234 || streams[0].Updated.UnixMilli() != 1234 {
				t.Fatalf("existing environment did not receive its default stream: %v", err)
			}
			list, err := ListEmailStreamSuppressions(ctx, "old-env", DefaultEmailStream)
			if err != nil || len(list) != 1 || list[0].Email != "old@example.test" || list[0].CreatedAt.UnixMilli() != 222 {
				t.Fatalf("default stream lost the existing suppression list: %v", err)
			}
			created, err := CreateProjectEnvironment(ctx, "__messagepit_legacy_project__", "Generated")
			if err != nil {
				t.Fatalf("create environment after upgrade: %v", err)
			}
			stream, err := GetEmailStream(ctx, created.ID, DefaultEmailStream)
			if err != nil || stream.Archived || stream.Revision != 1 || !stream.Created.Equal(created.Created) {
				t.Fatalf("new environment did not receive its default stream: %v", err)
			}
			for _, env := range []string{"old-env", created.ID} {
				query := fmt.Sprintf(`INSERT INTO %s (EnvironmentID, ID, Name, Description, Revision, Created, Updated, Archived) VALUES (?, 'alerts', 'Alerts', '', 1, 1, 1, 0)`, tenant("email_streams"))
				if _, err := db.Exec(query, env); err != nil {
					t.Fatal(err)
				}
				query = fmt.Sprintf(`INSERT INTO %s (EnvironmentID, StreamID, AddressKey, Email, Created) VALUES (?, 'alerts', 'named@example.test', 'named@example.test', 1)`, tenant("email_stream_suppressions"))
				if _, err := db.Exec(query, env); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("idempotent migration rerun failed: %v", err)
			}
			if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE ID = 'old-env'`, tenant("project_environments"))); err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"email_streams", "email_stream_suppressions", "email_suppressions"} {
				var oldCount, otherCount int
				query := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE EnvironmentID = ?`, tenant(table))
				if err := db.QueryRow(query, "old-env").Scan(&oldCount); err != nil {
					t.Fatal(err)
				}
				other := created.ID
				if table == "email_suppressions" {
					other = "other-env"
				}
				if err := db.QueryRow(query, other).Scan(&otherCount); err != nil || oldCount != 0 || otherCount == 0 {
					t.Fatalf("environment cleanup crossed scope or left rows in %s: %v", table, err)
				}
			}
		})
	}
}
