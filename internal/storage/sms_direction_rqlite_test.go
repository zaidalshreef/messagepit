package storage

import (
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteSMSDirectionMigrationAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_DIRECTION_TEST") != "1" {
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
	setup("direction_rqlite")
	defer Close()
	if err := DeleteAllSMS(); err != nil {
		t.Fatal(err)
	}
	id, err := StoreSMS("sender", "recipient", "preserve", "account")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE direction_rqlite_sms_mailbox DROP COLUMN Direction`,
		`DELETE FROM direction_rqlite_schemas WHERE Version = '4.24.0'`,
		`CREATE TRIGGER direction_rqlite_reject_marker BEFORE INSERT ON direction_rqlite_schemas WHEN NEW.Version = '4.24.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('direction_rqlite_sms_mailbox') WHERE name = 'Direction'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM direction_rqlite_schemas WHERE Version = '4.24.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER direction_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Body != "preserve" || message.Direction != "outbound" {
		t.Fatalf("rqlite migration changed an existing message: %v", err)
	}
}
