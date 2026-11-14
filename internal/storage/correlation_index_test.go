package storage

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestCorrelationIndexMigrationRollbackAndRetry(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "correlation-index.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{
				fmt.Sprintf(`DROP INDEX %s`, tenant("idx_correlation_ordered")),
				fmt.Sprintf(`CREATE INDEX %s ON %s (CorrelationID, Created DESC)`, tenant("idx_correlation_lookup"), tenant("capture_correlations")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version = '4.31.0'`, tenant("schemas")),
				fmt.Sprintf(`INSERT INTO %s (Kind, RecordID, CorrelationID, Created) VALUES ('sms', 'synthetic-record', 'flow', 123)`, tenant("capture_correlations")),
				fmt.Sprintf(`INSERT INTO %s (Kind, RecordID, EnvironmentID) VALUES ('sms', 'synthetic-record', 'env')`, tenant("message_ownership")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.31.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, tenant("reject_correlation_index_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected failure")
			}
			var oldIndex, newIndex, marker int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, tenant("idx_correlation_lookup")).Scan(&oldIndex); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, tenant("idx_correlation_ordered")).Scan(&newIndex); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.31.0'`, tenant("schemas"))).Scan(&marker); err != nil {
				t.Fatal(err)
			}
			if oldIndex != 1 || newIndex != 0 || marker != 0 {
				t.Fatal("failed migration did not restore the previous index and marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_correlation_index_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry: %v", err)
			}
			records, next, err := ListCorrelatedRecordsPage(context.Background(), "env", "flow", "", 100)
			if err != nil || len(records) != 1 || records[0].ID != "synthetic-record" || next != "" {
				t.Fatalf("existing records after migration: %+v, %q, %v", records, next, err)
			}
			query := fmt.Sprintf(`EXPLAIN QUERY PLAN SELECT c.Kind, c.RecordID, c.Created FROM %s c JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID WHERE o.EnvironmentID = ? AND c.CorrelationID = ? ORDER BY c.Created DESC, c.Kind, c.RecordID LIMIT ?`, tenant("capture_correlations"), tenant("message_ownership"))
			rows, err := db.Query(query, "env", "flow", 101)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var plan []string
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatal(err)
				}
				plan = append(plan, detail)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			t.Logf("Synthetic SQLite page plan: %s", strings.Join(plan, "; "))
		})
	}
}
