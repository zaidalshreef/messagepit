package storage

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteSMSQueueMigrationRollbackAndRetry(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_QUEUE_TEST") != "1" {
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
	setup("sms_queue_migrate_1115")
	defer Close()
	id, err := StoreTwilioSMS(context.Background(), "", nil, "", false, SMSMessage{From: "a", To: "b", Body: "preserve", AccountSID: "account"})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE ` + tenant("sms_mailbox") + ` DROP COLUMN QueueState`,
		`DELETE FROM ` + tenant("schemas") + ` WHERE Version = '4.45.0'`,
		`CREATE TRIGGER ` + tenant("reject_queue_marker") + ` BEFORE INSERT ON ` + tenant("schemas") + ` WHEN NEW.Version = '4.45.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted rejected marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = 'QueueState'`, tenant("sms_mailbox")).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("schemas") + ` WHERE Version = '4.45.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER ` + tenant("reject_queue_marker")); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration did not recover: %v", err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Body != "preserve" || message.Queue != nil {
		t.Fatal("migration changed legacy capture")
	}
}
