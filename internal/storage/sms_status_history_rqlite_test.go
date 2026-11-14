package storage

import (
	"context"
	"errors"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteRejectsWorkspaceSMSStatusAndKeepsStandaloneCapture(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_STATUS_TEST") != "1" {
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
	setup("status_rqlite")
	defer Close()
	ctx := context.Background()
	id, err := StoreTwilioSMS(ctx, "", nil, "", false, SMSMessage{From: "sender", To: "recipient", AccountSID: "account", Body: "preserve"})
	if err != nil {
		t.Fatal(err)
	}
	var tables, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'status_rqlite_sms_callback_history'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM status_rqlite_schemas WHERE Version = '4.33.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || markers != 0 {
		t.Fatal("SQLite workspace history unexpectedly installed on rqlite")
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, SMSMessage{}, SMSCallbackJob{}); !errors.Is(err, ErrSMSStatusRequiresSQLite) {
		t.Fatalf("rqlite queue was not explicitly rejected: %v", err)
	}
	if _, _, err := ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, id); !errors.Is(err, ErrSMSStatusRequiresSQLite) {
		t.Fatalf("rqlite activity was not explicitly rejected: %v", err)
	}
	Close()
	for _, mode := range []string{"open", "local"} {
		config.OpenWorkspace, config.LocalAuth = mode == "open", mode == "local"
		if err := InitDB(); err == nil {
			t.Fatalf("rqlite accepted %s workspace", mode)
		}
	}
	config.OpenWorkspace, config.LocalAuth = false, false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Body != "preserve" || message.AccountSID != "account" {
		t.Fatalf("standalone SMS did not survive reconnect: %v", err)
	}
}
