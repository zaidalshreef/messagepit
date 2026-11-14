package storage

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteSMSFeedbackMigrationAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_FEEDBACK_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("feedback_rqlite")
	defer Close()
	ctx := context.Background()
	old, err := StoreTwilioSMS(ctx, "", nil, "", false, SMSMessage{AccountSID: "ACsynthetic", From: "sender", To: "recipient", Body: "preserve"})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE feedback_rqlite_sms_mailbox DROP COLUMN FeedbackConfirmedAt`,
		`DELETE FROM feedback_rqlite_schemas WHERE Version = '4.32.0'`,
		`CREATE TRIGGER feedback_rqlite_reject_marker BEFORE INSERT ON feedback_rqlite_schemas WHEN NEW.Version = '4.32.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('feedback_rqlite_sms_mailbox') WHERE name = 'FeedbackConfirmedAt'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM feedback_rqlite_schemas WHERE Version = '4.32.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER feedback_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("rqlite migration retry failed: %v", err)
	}
	previous, err := GetSMS(old)
	if err != nil || previous.Body != "preserve" || previous.Feedback != "" || previous.FeedbackConfirmedAt != -1 {
		t.Fatalf("legacy rqlite record changed: %v", err)
	}
	id, err := StoreTwilioSMS(ctx, "", nil, "", false, SMSMessage{AccountSID: "ACsynthetic", From: "sender", To: "recipient", Body: "test", Feedback: "unconfirmed"})
	if err != nil {
		t.Fatal(err)
	}
	at, err := ConfirmTwilioSMSFeedback(ctx, ServiceToken{}, "ACsynthetic", id)
	if err != nil || at <= 0 {
		t.Fatalf("rqlite confirmation failed: %v", err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Feedback != "confirmed" || message.FeedbackConfirmedAt != at {
		t.Fatalf("rqlite confirmation did not survive reconnect: %v", err)
	}
}
