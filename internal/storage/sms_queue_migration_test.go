package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSQueueMigrationRollbackAndRetry(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "queue-migration.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE sms_mailbox DROP COLUMN QueueState`,
		`DELETE FROM schemas WHERE Version = '4.45.0'`,
		`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, AccountSID, Created, MediaURLs) VALUES ('old', 'sender', 'recipient', 'preserve', 'account', 1, '[]')`,
		`CREATE TRIGGER reject_queue_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.45.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sms_mailbox') WHERE name = 'QueueState'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schemas WHERE Version = '4.45.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_queue_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration did not recover: %v", err)
	}
	message, err := GetSMS("old")
	if err != nil || message.Body != "preserve" || message.Queue != nil {
		t.Fatal("migration changed legacy capture")
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET QueueState = '{"synthetic-private":1}' WHERE ID = 'old'`); err != nil {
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
			t.Fatal("corrupt queue state accepted or exposed")
		}
	}
}

func TestSMSQueueExpiryBoundary(t *testing.T) {
	expired := `{"validity_seconds":1,"hold_ms":1000,"entered_at":1000,"deadline":2000,"ready_at":2000,"resolved_at":2000,"outcome":"expired"}`
	queue, err := smsQueueView(expired, "outbound", nil)
	if err != nil || queue.State != "expired" || queue.ErrorCode != 30036 {
		t.Fatal("deadline equality did not expire")
	}
	wrong := strings.Replace(expired, `"expired"`, `"handed_off"`, 1)
	if _, err := smsQueueView(wrong, "outbound", nil); err == nil {
		t.Fatal("handoff accepted at expiry boundary")
	}
	handoff := `{"validity_seconds":1,"hold_ms":999,"entered_at":1000,"deadline":2000,"ready_at":1999,"resolved_at":1999,"outcome":"handed_off"}`
	queue, err = smsQueueView(handoff, "outbound", nil)
	if err != nil || queue.State != "handed_off" {
		t.Fatal("handoff before deadline was rejected")
	}
}
