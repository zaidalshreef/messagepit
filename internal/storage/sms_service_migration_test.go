package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSServiceMigrationRollbackAndRetry(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "service-migration.db"))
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
		`ALTER TABLE sms_mailbox DROP COLUMN MessagingServiceSID`,
		`DELETE FROM schemas WHERE Version = '4.12.0'`,
		`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, Created, MediaURLs) VALUES ('old', 'sender', 'recipient', 'preserve', 1, '["https://media.example.test/file"]')`,
		`CREATE TRIGGER reject_service_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.12.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sms_mailbox') WHERE name = 'MessagingServiceSID'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.12.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_service_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration could not be retried: %v", err)
	}
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" || len(message.MediaURLs) != 1 || message.MediaURLs[0] != "https://media.example.test/file" || message.MessagingServiceSID != "" {
		t.Fatalf("legacy SMS changed during migration: %v", err)
	}
}
