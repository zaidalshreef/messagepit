package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSStatusHistoryMigrationRollbackAndRetry(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "status-migration.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`DROP TRIGGER delete_sms_callback_history`, `DROP TRIGGER delete_environment_sms_callback_history`, `DROP TABLE sms_callback_history`,
		`DELETE FROM schemas WHERE Version = '4.33.0'`,
		`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, Created) VALUES ('old', 'sender', 'recipient', 'preserve', 1)`,
		`INSERT INTO sms_callback_reports (RecordID, EnvironmentID, State, Attempts, Updated) VALUES ('old', 'legacy-default', 'completed', '[{"status":"queued","attempt":1,"outcome":"accepted","http_status":204}]', 1)`,
		`CREATE TRIGGER reject_status_history_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.33.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected version marker")
	}
	var tables, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'sms_callback_history'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.33.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || markers != 0 {
		t.Fatal("failed migration left table or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_status_history_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration could not be retried: %v", err)
	}
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" {
		t.Fatalf("legacy capture changed: %v", err)
	}
	var state string
	if err := db.QueryRow(`SELECT State FROM sms_callback_reports WHERE RecordID = 'old'`).Scan(&state); err != nil || state != "completed" {
		t.Fatalf("legacy callback report changed: %v", err)
	}
}
