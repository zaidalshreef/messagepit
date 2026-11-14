package storage

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSDirectionIsPreservedInDetailListAndSearch(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "sms-direction.db"))
	setup("")
	defer Close()
	id, err := StoreSMS("sender", "recipient", "synthetic incoming", "account")
	if err != nil {
		t.Fatal(err)
	}
	var direction string
	if err := db.QueryRow(`SELECT Direction FROM sms_mailbox WHERE ID = ?`, id).Scan(&direction); err != nil || direction != "outbound" {
		t.Fatalf("existing SMS did not default to outbound: %q, %v", direction, err)
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET Direction = 'inbound' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ListSMS(0, 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v", err)
	}
	search, _, err := SearchSMS("synthetic", 0, 10)
	if err != nil || len(search) != 1 {
		t.Fatalf("search: %v", err)
	}
	for _, value := range []any{message, list[0], search[0]} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(data, &decoded); err != nil || decoded["Direction"] != "inbound" {
			t.Fatal("SMS direction was not present in a capture response")
		}
	}
}

func TestSMSDirectionMigrationRollsBackAndPreservesOldMessages(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "direction-migration.db"))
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
		`ALTER TABLE sms_mailbox DROP COLUMN Direction`,
		`DELETE FROM schemas WHERE Version = '4.24.0'`,
		`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, Created) VALUES ('old', 'sender', 'recipient', 'preserve', 1)`,
		`CREATE TRIGGER reject_direction_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.24.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sms_mailbox') WHERE name = 'Direction'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.24.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_direction_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" || message.Direction != "outbound" {
		t.Fatalf("migration changed an existing message: %v", err)
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET Direction = 'unrecognized' WHERE ID = 'old'`); err == nil {
		t.Fatal("migration accepted an invalid direction")
	}
}
