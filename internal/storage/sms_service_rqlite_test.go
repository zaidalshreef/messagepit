package storage

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteSMSServiceMigrationAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_MMS_TEST") != "1" {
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
	setup("service_rqlite")
	defer Close()
	id, err := StoreTwilioSMS(context.Background(), "", nil, "", false, SMSMessage{
		From: "sender", To: "recipient", Body: "preserve", MessagingServiceSID: "MG0123456789abcdef0123456789abcdef", MediaURLs: []string{"https://media.example.test/file"},
	})
	if err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || message.MessagingServiceSID == "" {
		t.Fatalf("rqlite lost the service ID: %v", err)
	}
	for _, statement := range []string{
		`ALTER TABLE service_rqlite_sms_mailbox DROP COLUMN MessagingServiceSID`,
		`DELETE FROM service_rqlite_schemas WHERE Version = '4.12.0'`,
		`CREATE TRIGGER service_rqlite_reject_marker BEFORE INSERT ON service_rqlite_schemas WHEN NEW.Version = '4.12.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('service_rqlite_sms_mailbox') WHERE name = 'MessagingServiceSID'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM service_rqlite_schemas WHERE Version = '4.12.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER service_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("rqlite migration could not be retried: %v", err)
	}
	message, err = GetSMS(id)
	if err != nil || message.Body != "preserve" || len(message.MediaURLs) != 1 || message.MediaURLs[0] != "https://media.example.test/file" || message.MessagingServiceSID != "" {
		t.Fatalf("legacy rqlite SMS changed during retry: %v", err)
	}
}
