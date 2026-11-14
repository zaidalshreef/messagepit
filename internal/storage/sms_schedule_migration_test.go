package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestScheduledSMSMigrationRollbackAndRetry(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "sms-schedule-migration.db"))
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
	checkScheduledSMSColumns(t, "", 4)
	if _, err := db.Exec(`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, Created) VALUES ('old', 'sender', 'recipient', 'preserve', 1)`); err != nil {
		t.Fatal(err)
	}
	removeScheduledSMSMigration(t, "")
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected version marker")
	}
	checkScheduledSMSColumns(t, "", 0)
	var marker, index int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.34.0'`).Scan(&marker); err != nil || marker != 0 {
		t.Fatal("failed migration left a version marker")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_sms_scheduled_work_due'`).Scan(&index); err != nil || index != 0 {
		t.Fatal("failed migration left a scheduled work index")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_scheduled_sms_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration could not be retried: %v", err)
	}
	checkScheduledSMSColumns(t, "", 4)
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" {
		t.Fatalf("existing message changed during migration: %v", err)
	}
	var due, canceled, next int64
	var callback string
	if err := db.QueryRow(`SELECT ScheduledAt, CanceledAt, ScheduledWork, ScheduledWorkNext FROM sms_mailbox WHERE ID = 'old'`).Scan(&due, &canceled, &callback, &next); err != nil || due != 0 || canceled != 0 || callback != "" || next != 0 {
		t.Fatal("existing message acquired scheduled work")
	}
}

func checkScheduledSMSColumns(t *testing.T, prefix string, want int) {
	t.Helper()
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM pragma_table_info('%ssms_mailbox') WHERE name IN ('ScheduledAt', 'CanceledAt', 'ScheduledWork', 'ScheduledWorkNext')`, prefix)
	if err := db.QueryRow(query).Scan(&count); err != nil || count != want {
		t.Fatalf("scheduled SMS migration has %d columns, want %d: %v", count, want, err)
	}
}

func removeScheduledSMSMigration(t *testing.T, prefix string) {
	t.Helper()
	for _, statement := range []string{
		fmt.Sprintf(`DROP INDEX %sidx_sms_scheduled_work_due`, prefix),
		fmt.Sprintf(`ALTER TABLE %ssms_mailbox DROP COLUMN ScheduledAt`, prefix),
		fmt.Sprintf(`ALTER TABLE %ssms_mailbox DROP COLUMN CanceledAt`, prefix),
		fmt.Sprintf(`ALTER TABLE %ssms_mailbox DROP COLUMN ScheduledWork`, prefix),
		fmt.Sprintf(`ALTER TABLE %ssms_mailbox DROP COLUMN ScheduledWorkNext`, prefix),
		fmt.Sprintf(`DELETE FROM %sschemas WHERE Version = '4.34.0'`, prefix),
		fmt.Sprintf(`CREATE TRIGGER %sreject_scheduled_sms_marker BEFORE INSERT ON %sschemas WHEN NEW.Version = '4.34.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, prefix, prefix),
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}
