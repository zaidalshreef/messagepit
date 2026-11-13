package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSharedSchemaMigrationFailureRollsBackAndCanRetry(t *testing.T) {
	for _, test := range []struct {
		name, setup, cleanup string
	}{
		{
			name:    "schema statement fails",
			setup:   `CREATE TABLE idx_ownership_environment (blocked INTEGER)`,
			cleanup: `DROP TABLE idx_ownership_environment`,
		},
		{
			name:    "version marker fails",
			setup:   `CREATE TRIGGER reject_test_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.2.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
			cleanup: `DROP TRIGGER reject_test_marker`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = "", "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() {
				_ = db.Close()
				db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant
			}()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{
				`DROP TABLE message_ownership`,
				`DELETE FROM schemas WHERE Version = '4.2.0'`,
				`CREATE TABLE synthetic_sentinel (Value TEXT NOT NULL)`,
				`INSERT INTO synthetic_sentinel (Value) VALUES ('preserve')`,
				test.setup,
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted the injected failure")
			}
			var tableExists, markerExists int
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='message_ownership')`).Scan(&tableExists); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM schemas WHERE Version = '4.2.0')`).Scan(&markerExists); err != nil {
				t.Fatal(err)
			}
			if tableExists != 0 || markerExists != 0 {
				t.Fatal("failed migration left partial schema changes or a version marker")
			}
			if _, err := db.Exec(test.cleanup); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration could not be retried: %v", err)
			}
			var sentinel string
			if err := db.QueryRow(`SELECT Value FROM synthetic_sentinel`).Scan(&sentinel); err != nil || sentinel != "preserve" {
				t.Fatalf("existing synthetic data changed after retry: %v", err)
			}
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM schemas WHERE Version = '4.2.0')`).Scan(&markerExists); err != nil || markerExists != 1 {
				t.Fatal("successful retry did not record its version")
			}
		})
	}
}

func TestHTTPMockSchemaFailureRollsBackAndCanRetry(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "mock-migration.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		_ = db.Close()
		db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant
	}()
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`DELETE FROM schemas WHERE Version = '4.14.0'`,
		`DROP TRIGGER delete_environment_http_mock_rules`,
		`DROP TABLE http_mock_rules`,
		`DELETE FROM schemas WHERE Version = '4.13.0'`,
		`CREATE TABLE synthetic_sentinel (Value TEXT NOT NULL)`,
		`INSERT INTO synthetic_sentinel VALUES ('preserve')`,
		`CREATE TRIGGER reject_mock_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.13.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted the injected failure")
	}
	var tableExists, markerExists int
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='http_mock_rules')`).Scan(&tableExists); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM schemas WHERE Version='4.13.0')`).Scan(&markerExists); err != nil {
		t.Fatal(err)
	}
	if tableExists != 0 || markerExists != 0 {
		t.Fatal("failed migration left partial schema changes")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_mock_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration retry failed: %v", err)
	}
	var sentinel string
	if err := db.QueryRow(`SELECT Value FROM synthetic_sentinel`).Scan(&sentinel); err != nil || sentinel != "preserve" {
		t.Fatalf("migration changed existing data: %v", err)
	}
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM schemas WHERE Version='4.13.0')`).Scan(&markerExists); err != nil || markerExists != 1 {
		t.Fatal("successful retry did not record the migration")
	}
}
