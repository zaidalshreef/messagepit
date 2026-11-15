package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestForcedMMSMigrationRollbackAndRetry(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "mms-migration.db"))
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
		`ALTER TABLE sms_mailbox DROP COLUMN ForcedMMS`,
		`DELETE FROM schemas WHERE Version = '4.42.0'`,
		`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, AccountSID, Created, MediaURLs) VALUES ('old', 'sender', 'recipient', 'preserve', 'account', 1, '[]')`,
		`CREATE TRIGGER reject_mms_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.42.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sms_mailbox') WHERE name = 'ForcedMMS'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.42.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_mms_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration could not be retried: %v", err)
	}
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" || message.ForcedMMS {
		t.Fatalf("legacy SMS changed during migration: %v", err)
	}
	// An invalid database value must fail closed without disclosing that value.
	if _, err := db.Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET ForcedMMS = 'synthetic-private' WHERE ID = 'old'`); err != nil {
		t.Fatal(err)
	}
	checks := []func() error{
		func() error { _, err := GetSMS("old"); return err },
		func() error { _, err := ListSMS(0, 10); return err },
		func() error { _, _, err := SearchSMS("preserve", 0, 10); return err },
		func() error {
			_, err := ListTwilioSMSPage(context.Background(), "", "account", "", "", "", "", nil, 10)
			return err
		},
	}
	for _, check := range checks {
		if err := check(); err == nil || strings.Contains(err.Error(), "synthetic-private") {
			t.Fatal("corrupt MMS mode was accepted or exposed")
		}
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET ForcedMMS = 0 WHERE ID = 'old'`); err != nil {
		t.Fatal(err)
	}
	if _, err := GetSMS("old"); err != nil {
		t.Fatalf("capture could not be read after correction: %v", err)
	}
}
