package storage

import (
	"net/url"
	"os"
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

// Run only with the isolated local rqlite fixture, never against an existing database.
func TestRqliteSMSMediaMigrationAndRecovery(t *testing.T) {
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
	setup("mms_rqlite")
	defer Close()
	links := []string{"https://media.example.test/a.png?token=synthetic", "http://127.0.0.1/b.pdf"}
	id, err := StoreSMS("from", "to", "preserve", "account", links...)
	if err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || !reflect.DeepEqual(message.MediaURLs, links) {
		t.Fatalf("rqlite media did not round trip: %v", err)
	}
	list, err := ListSMS(0, 10)
	if err != nil || len(list) != 1 || list[0].MediaCount != 2 {
		t.Fatalf("rqlite list lost the media count: %v", err)
	}
	for _, statement := range []string{
		`ALTER TABLE mms_rqlite_sms_mailbox DROP COLUMN MediaURLs`,
		`DELETE FROM mms_rqlite_schemas WHERE Version = '4.11.0'`,
		`CREATE TRIGGER mms_rqlite_reject_marker BEFORE INSERT ON mms_rqlite_schemas WHEN NEW.Version = '4.11.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('mms_rqlite_sms_mailbox') WHERE name = 'MediaURLs'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM mms_rqlite_schemas WHERE Version = '4.11.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER mms_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("rqlite migration could not be retried: %v", err)
	}
	message, err = GetSMS(id)
	if err != nil || message.Body != "preserve" || len(message.MediaURLs) != 0 {
		t.Fatalf("legacy rqlite SMS changed during retry: %v", err)
	}
}
