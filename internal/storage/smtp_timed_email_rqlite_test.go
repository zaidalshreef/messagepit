package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

// Run only against the disposable loopback rqlite node.
func TestRqliteSMTPTimedTransactions(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMTP_SCHEDULE_TEST") != "1" {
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
	config.LocalAuth, config.OpenWorkspace, config.MaxMessages = false, false, 0
	setup("smtp_timed_rqlite")
	defer Close()
	ctx := context.Background()
	if err := DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM ` + tenant("scheduled_emails")); err != nil {
		t.Fatal(err)
	}
	first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	last := first.Add(time.Hour)
	batch := []TimedEmailCapture{
		smtpTimedCapture("immediate", "rqlite-mixed", time.Time{}),
		smtpTimedCapture("first", "rqlite-mixed", first),
		smtpTimedCapture("last", "rqlite-mixed", last),
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER smtp_timed_enqueue_failure BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("scheduled_emails"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS smtp_timed_enqueue_failure`)
	if _, err := StoreSMTPTimedCaptures(ctx, "", "", batch, nil, true); err == nil || CountTotal() != 0 {
		t.Fatal("rqlite enqueue failure did not roll back the immediate capture")
	}
	requireSMTPQueue(t, "", 0, 0)
	if _, err := db.Exec(`DROP TRIGGER smtp_timed_enqueue_failure`); err != nil {
		t.Fatal(err)
	}
	if id, err := StoreSMTPTimedCaptures(ctx, "", "", batch, nil, true); err != nil || id == "" {
		t.Fatalf("rqlite mixed enqueue failed: %v", err)
	}
	requireSMTPQueue(t, "", 1, 2)
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER smtp_timed_release_failure BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("mailbox_data"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS smtp_timed_release_failure`)
	if err := processScheduledEmails(ctx, first); err == nil || CountTotal() != 1 {
		t.Fatal("rqlite release failure did not roll back")
	}
	if items := requireSMTPQueue(t, "", 1, 2); items[0].Attempts != 1 {
		t.Fatal("failed rqlite batch was not retained for retry")
	}
	if _, err := db.Exec(`DROP TRIGGER smtp_timed_release_failure`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, first.Add(scheduledRetryDelay)); err != nil || CountTotal() != 2 {
		t.Fatalf("rqlite release did not recover: %v", err)
	}
	requireSMTPQueue(t, "", 1, 1)
	if err := processScheduledEmails(ctx, last); err != nil || CountTotal() != 3 {
		t.Fatalf("rqlite later recipient did not release: %v", err)
	}
	requireSMTPQueue(t, "", 0, 0)
	if id, err := StoreSMTPTimedCaptures(ctx, "", "", batch, nil, true); err != nil || id != "" {
		t.Fatalf("rqlite existing duplicate did not suppress mixed transaction: id=%q err=%v", id, err)
	}

	duplicates := []TimedEmailCapture{smtpTimedCapture("first", "rqlite-duplicate", first), smtpTimedCapture("last", "rqlite-duplicate", last)}
	for i := 0; i < 2; i++ {
		if _, err := StoreSMTPTimedCaptures(ctx, "", "", duplicates, nil, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := processScheduledEmails(ctx, first); err != nil || CountTotal() != 4 {
		t.Fatalf("rqlite duplicate decision failed: %v", err)
	}
	requireSMTPQueue(t, "", 1, 1)
	if err := processScheduledEmails(ctx, last); err != nil || CountTotal() != 5 {
		t.Fatalf("rqlite duplicate transaction did not finish: %v", err)
	}
	requireSMTPQueue(t, "", 0, 0)

	queue := tenant("scheduled_emails")
	_, err = db.Exec(`INSERT INTO `+queue+` (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES ('byte-limit', '', ?, ?, '', '', 1, '{}', ?)`, time.Now().UnixMilli(), first.UnixMilli(), MaxScheduledEmailBytes)
	if err != nil {
		t.Fatal(err)
	}
	limited := []TimedEmailCapture{smtpTimedCapture("immediate", "rqlite-limit", time.Time{}), smtpTimedCapture("later", "rqlite-limit", first)}
	if _, err := StoreSMTPTimedCaptures(ctx, "", "", limited, nil, true); !errors.Is(err, ErrScheduledEmailLimit) || CountTotal() != 5 {
		t.Fatalf("rqlite limit was not atomic: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM ` + queue + ` WHERE ID = 'byte-limit'`); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 5; i++ {
		raceID := fmt.Sprintf("rqlite-race-%d", i)
		race := []TimedEmailCapture{smtpTimedCapture("one", raceID, first), smtpTimedCapture("two", raceID, first)}
		id, err := StoreSMTPTimedCaptures(ctx, "", "", race, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		before := CountTotal()
		start := make(chan struct{})
		canceled, processed := make(chan error, 1), make(chan error, 1)
		go func() { <-start; canceled <- CancelScheduledEmail(ctx, "", id) }()
		go func() { <-start; processed <- processScheduledEmails(ctx, first) }()
		close(start)
		cancelErr, processErr := <-canceled, <-processed
		after := CountTotal()
		if processErr != nil || !(cancelErr == nil && after == before || errors.Is(cancelErr, ErrScheduledEmailNotFound) && after == before+2) {
			t.Fatalf("rqlite cancel/release race: cancel=%v process=%v before=%d after=%d", cancelErr, processErr, before, after)
		}
		requireSMTPQueue(t, "", 0, 0)
	}
}
