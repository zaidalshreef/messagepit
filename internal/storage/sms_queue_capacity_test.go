package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSQueueCapacityIsolation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "queue-capacity.db"))
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("queue_capacity")
	defer Close()
	ctx := context.Background()
	due := time.Now().Add(time.Hour)
	query := `WITH RECURSIVE n(v) AS (VALUES(1) UNION ALL SELECT v+1 FROM n WHERE v<100) INSERT INTO ` + tenant("sms_mailbox") + ` (ID, FromNumber, ToNumber, Body, Created, ScheduledAt, ScheduledWork, ScheduledWorkNext) SELECT printf('scheduled-%d', v), 'a', 'b', 'synthetic', 1, ?, '{}', ? FROM n`
	if _, err := db.Exec(query, due.UnixMilli(), due.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", QueueOptions: &SMSQueueOptions{ValiditySeconds: 1}}
	zeroID, _ := NewTwilioSMSID(false)
	if _, err := StoreQueuedTwilioSMS(ctx, "", nil, "", message, zeroID, nil); err != nil {
		t.Fatalf("full schedule blocked zero hold: %v", err)
	}
	var next int64
	if err := db.QueryRow(`SELECT ScheduledWorkNext FROM `+tenant("sms_mailbox")+` WHERE ID = ?`, zeroID).Scan(&next); err != nil || next != 0 {
		t.Fatal("zero-hold item unnecessarily reserved queue work")
	}
	message.QueueOptions.HoldMilliseconds = 2000
	heldID, _ := NewTwilioSMSID(false)
	if _, err := StoreQueuedTwilioSMS(ctx, "", nil, "", message, heldID, nil); err != nil {
		t.Fatalf("full schedule blocked immediate queue: %v", err)
	}
	query = `WITH RECURSIVE n(v) AS (VALUES(1) UNION ALL SELECT v+1 FROM n WHERE v<99) INSERT INTO ` + tenant("sms_mailbox") + ` (ID, FromNumber, ToNumber, Body, Created, ScheduledWork, ScheduledWorkNext) SELECT printf('held-%d', v), 'a', 'b', 'synthetic', 1, '{}', ? FROM n`
	if _, err := db.Exec(query, due.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	fullID, _ := NewTwilioSMSID(false)
	if _, err := StoreQueuedTwilioSMS(ctx, "", nil, "", message, fullID, nil); !errors.Is(err, ErrScheduledSMSUnavailable) {
		t.Fatalf("full immediate queue accepted another item: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM ` + tenant("sms_mailbox") + ` WHERE ID LIKE 'scheduled-%'`); err != nil {
		t.Fatal(err)
	}
	scheduled := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MG0123456789abcdef0123456789abcdef"}
	scheduledID, _ := NewTwilioSMSID(false)
	if _, err := StoreScheduledTwilioSMS(ctx, "", nil, "", scheduled, scheduledID, due, nil); err != nil {
		t.Fatalf("full immediate queue blocked a schedule: %v", err)
	}
}
