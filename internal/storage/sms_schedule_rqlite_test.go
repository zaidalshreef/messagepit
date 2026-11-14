package storage

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteScheduledSMSMigrationAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_SCHEDULE_TEST") != "1" {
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
	setup("sms_schedule_rqlite")
	defer Close()
	checkScheduledSMSColumns(t, "sms_schedule_rqlite_", 4)
	id, err := StoreTwilioSMS(context.Background(), "", nil, "", false, SMSMessage{From: "sender", To: "recipient", Body: "preserve"})
	if err != nil {
		t.Fatal(err)
	}
	removeScheduledSMSMigration(t, "sms_schedule_rqlite_")
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected version marker")
	}
	checkScheduledSMSColumns(t, "sms_schedule_rqlite_", 0)
	var marker, index int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_schedule_rqlite_schemas WHERE Version = '4.34.0'`).Scan(&marker); err != nil || marker != 0 {
		t.Fatal("failed migration left a version marker")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'sms_schedule_rqlite_idx_sms_scheduled_work_due'`).Scan(&index); err != nil || index != 0 {
		t.Fatal("failed migration left a scheduled work index")
	}
	if _, err := db.Exec(`DROP TRIGGER sms_schedule_rqlite_reject_scheduled_sms_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("rqlite migration could not be retried: %v", err)
	}
	checkScheduledSMSColumns(t, "sms_schedule_rqlite_", 4)
	message, err := GetSMS(id)
	if err != nil || message.Body != "preserve" {
		t.Fatalf("existing rqlite SMS changed during migration: %v", err)
	}
}
