package storage

import (
	"context"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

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

func TestRqliteScheduledSMSStoreCancelAndRestart(t *testing.T) {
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
	oldWebhook := WebhookFunc
	notifications := 0
	WebhookFunc = func(any) { notifications++ }
	t.Cleanup(func() { WebhookFunc = oldWebhook })
	setup("sms_schedule_store_rqlite")
	defer Close()
	ctx := context.Background()
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	if _, err := StoreScheduledTwilioSMS(ctx, "", nil, "", message, id, due, nil); err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	got, err := GetSMS(id)
	if err != nil || got.ScheduledAt != due.UnixMilli() || got.CanceledAt != 0 {
		t.Fatal("scheduled rqlite capture did not survive reconnect")
	}
	start := make(chan struct{})
	results := make(chan error, 10)
	var group sync.WaitGroup
	for range 10 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results <- CancelScheduledTwilioSMS(ctx, ServiceToken{}, "account", id)
		}()
	}
	close(start)
	group.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrScheduledSMSNotPending) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("%d competing rqlite cancellations succeeded", success)
	}
	got, err = GetSMS(id)
	if err != nil || got.CanceledAt <= 0 || got.CanceledAt >= got.ScheduledAt {
		t.Fatal("rqlite cancellation was not persisted")
	}
	canceled, err := ClaimScheduledSMSWork(ctx, time.Now().Add(time.Second))
	if err != nil || canceled == nil || !canceled.Canceled || canceled.ReleasedNow {
		t.Fatalf("rqlite canceled work was not recovered: %v", err)
	}
	if err := FinishScheduledSMSWork(ctx, canceled, time.Now()); err != nil || notifications != 0 {
		t.Fatal("rqlite cancellation published a capture")
	}
	releasedID, _ := NewTwilioSMSID(false)
	if _, err := StoreScheduledTwilioSMS(ctx, "", nil, "", message, releasedID, time.Now().Add(time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	if notifications != 0 {
		t.Fatal("rqlite scheduled capture published before its due time")
	}
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, releasedID); err != nil {
		t.Fatal(err)
	}
	released, err := ClaimScheduledSMSWork(ctx, time.Now())
	if err != nil || released == nil || !released.ReleasedNow || released.Canceled {
		t.Fatalf("rqlite due work was not claimed: %v", err)
	}
	if err := NotifyScheduledSMSRelease(ctx, released); err != nil || notifications != 1 {
		t.Fatal("rqlite release did not publish one local capture")
	}
	if err := FinishScheduledSMSWork(ctx, released, time.Now()); err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	got, err = GetSMS(releasedID)
	if err != nil || got.ReleasedAt < past || got.StoppedAt != 0 {
		t.Fatal("rqlite release state was not durable")
	}
}
