package storage

import (
	"context"
	"errors"
	"net/url"
	"os"
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

// Run only against an independently owned disposable single-node rqlite fixture.
func TestRqliteSMSMediaDeleteMigrationRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_MEDIA_DELETE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" || target.RawQuery != "" || target.Fragment != "" || target.User != nil {
		t.Fatal("fixture must use the isolated loopback rqlite gateway")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("sms_media_delete_rqlite")
	defer Close()
	links := []string{"https://example.test/one", "https://example.test/two"}
	id, err := StoreSMS("from", "to", "body", "account", links...)
	if err != nil {
		t.Fatal(err)
	}
	checkSMSMediaOrdinalMigrationRollback(t, "sms_media_delete_rqlite_", id, links)
	// Rqlite has no scoped callback table. An unexpected inbound row must fail
	// closed instead of bypassing the pending-callback guard.
	if _, err := db.Exec(`UPDATE sms_media_delete_rqlite_sms_mailbox SET Direction = 'inbound' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	inbound, err := GetSMS(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteTwilioSMSMedia(context.Background(), ServiceToken{}, "account", inbound, 0, 1); !errors.Is(err, ErrSMSMediaConflict) {
		t.Fatalf("unexpected rqlite inbound deletion outcome: %v", err)
	}
	if _, err := db.Exec(`UPDATE sms_media_delete_rqlite_sms_mailbox SET AccountSID = 'other' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := DeleteTwilioSMSMedia(context.Background(), ServiceToken{}, "account", inbound, 0, 1); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("changed account did not deny deletion: %v", err)
	}
	if _, err := db.Exec(`UPDATE sms_media_delete_rqlite_sms_mailbox SET AccountSID = 'account' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sms_media_delete_rqlite_sms_mailbox SET Direction = 'outbound' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	snapshot, err := GetSMS(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteTwilioSMSMedia(context.Background(), ServiceToken{}, "account", snapshot, 0, 1); err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	got, err := GetSMS(id)
	if err != nil || !reflect.DeepEqual(got.MediaURLs, []string{links[1]}) || !reflect.DeepEqual(got.MediaOrdinals, []int{1}) || got.OriginalSegments != 1 {
		t.Fatal("single-node rqlite lost deletion or ordinal after reopen")
	}
}
