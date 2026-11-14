package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSRedactionMigrationRollbackAndRecovery(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "redaction-migration.db"))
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
	for _, statement := range []string{
		`ALTER TABLE sms_mailbox DROP COLUMN OriginalSegments`,
		`DELETE FROM schemas WHERE Version = '4.25.0'`,
		`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, Created) VALUES ('old', 'sender', 'recipient', 'preserve', 1)`,
		`CREATE TRIGGER reject_redaction_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.25.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sms_mailbox') WHERE name = 'OriginalSegments'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.25.0'`).Scan(&markers); err != nil || columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_redaction_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" || message.OriginalSegments != 0 {
		t.Fatalf("migration changed an existing message: %v", err)
	}
}
