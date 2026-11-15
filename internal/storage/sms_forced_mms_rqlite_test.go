package storage

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteForcedMMSMigrationAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_FORCED_MMS_TEST") != "1" {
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
	setup("forced_mms_rqlite")
	defer Close()
	id, err := StoreTwilioSMS(context.Background(), "", nil, "", false, SMSMessage{
		From: "sender", To: "recipient", Body: "preserve", MediaURLs: []string{"https://media.example.test/file"},
	})
	if err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || message.ForcedMMS {
		t.Fatalf("legacy rqlite capture unexpectedly requested MMS: %v", err)
	}
	for _, statement := range []string{
		`ALTER TABLE forced_mms_rqlite_sms_mailbox DROP COLUMN ForcedMMS`,
		`DELETE FROM forced_mms_rqlite_schemas WHERE Version = '4.42.0'`,
		`CREATE TRIGGER forced_mms_rqlite_reject_marker BEFORE INSERT ON forced_mms_rqlite_schemas WHEN NEW.Version = '4.42.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('forced_mms_rqlite_sms_mailbox') WHERE name = 'ForcedMMS'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM forced_mms_rqlite_schemas WHERE Version = '4.42.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER forced_mms_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("rqlite migration could not be retried: %v", err)
	}
	message, err = GetSMS(id)
	if err != nil || message.Body != "preserve" || len(message.MediaURLs) != 1 || message.MediaURLs[0] != "https://media.example.test/file" || message.ForcedMMS {
		t.Fatalf("legacy rqlite SMS changed during retry: %v", err)
	}
	forcedID, err := StoreTwilioSMS(context.Background(), "", nil, "", false, SMSMessage{From: "sender", To: "recipient", Body: "forced", ForcedMMS: true})
	if err != nil {
		t.Fatal(err)
	}
	forced, err := GetSMS(forcedID)
	if err != nil || !forced.ForcedMMS {
		t.Fatalf("rqlite lost forced MMS mode: %v", err)
	}
}
