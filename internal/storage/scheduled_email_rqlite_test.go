package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

// Run only against the disposable loopback rqlite node.
func TestRqliteScheduledEmailLifecycle(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SCHEDULE_TEST") != "1" {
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
	setup("scheduled_rqlite")
	defer Close()
	ctx := context.Background()
	if err := DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM ` + tenant("scheduled_emails")); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	captures := []EmailCapture{
		{Body: []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Scheduled one\r\n\r\nOne"), CaptureMetadata: map[string]string{"case": "one"}, Tags: []string{"scheduled"}},
		{Body: []byte("From: sender@example.test\r\nTo: two@example.test\r\nSubject: Scheduled two\r\n\r\nTwo")},
	}
	item, err := QueueEmailCaptures(ctx, "", "", captures, nil, due)
	if err != nil || item.ID == "" {
		t.Fatalf("queue on rqlite: %v", err)
	}
	if list, err := ListScheduledEmails(ctx, ""); err != nil || len(list) != 1 || list[0].ID != item.ID {
		t.Fatalf("rqlite queue did not persist: count=%d error=%v", len(list), err)
	}
	trigger := `CREATE TRIGGER fail_scheduled_rqlite BEFORE INSERT ON ` + tenant("mailbox") + ` WHEN (SELECT COUNT(*) FROM ` + tenant("mailbox") + `) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS fail_scheduled_rqlite`)
	if err := processScheduledEmails(ctx, due); err == nil || CountTotal() != 0 {
		t.Fatal("rqlite failure did not roll back the scheduled batch")
	}
	if list, err := ListScheduledEmails(ctx, ""); err != nil || len(list) != 1 || list[0].Attempts != 1 {
		t.Fatal("rqlite failure was not retained for retry")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_scheduled_rqlite`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due.Add(time.Minute)); err != nil || CountTotal() != 2 {
		t.Fatalf("rqlite retry failed: %v", err)
	}
	if list, err := ListScheduledEmails(ctx, ""); err != nil || len(list) != 0 {
		t.Fatal("released rqlite item remained queued")
	}
	items, err := List(0, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatal("rqlite captures are missing")
	}
	for _, summary := range items {
		if summary.Subject == "Scheduled one" {
			message, err := ReadMessage(summary.ID)
			if err != nil || message.CaptureMetadata["case"] != "one" {
				t.Fatal("rqlite scheduled metadata was lost")
			}
		}
	}
	item, err = QueueEmailCaptures(ctx, "", "", captures, nil, due)
	if err != nil || CancelScheduledEmail(ctx, "", item.ID) != nil {
		t.Fatal("rqlite cancellation failed")
	}
	if err := processScheduledEmails(ctx, due); err != nil || CountTotal() != 2 {
		t.Fatal("canceled rqlite messages were captured")
	}
	for i := 0; i < 5; i++ {
		item, err := QueueEmailCaptures(ctx, "", "", captures, nil, due)
		if err != nil {
			t.Fatal(err)
		}
		before := CountTotal()
		start := make(chan struct{})
		canceled, processed := make(chan error, 1), make(chan error, 1)
		go func() { <-start; canceled <- CancelScheduledEmail(ctx, "", item.ID) }()
		go func() { <-start; processed <- processScheduledEmails(ctx, due) }()
		close(start)
		cancelErr, processErr := <-canceled, <-processed
		if processErr != nil {
			t.Fatalf("rqlite release failed: %v", processErr)
		}
		after := CountTotal()
		switch {
		case cancelErr == nil && after == before:
		case errors.Is(cancelErr, ErrScheduledEmailNotFound) && after == before+2:
		default:
			t.Fatalf("rqlite cancel/release race: cancel=%v before=%d after=%d", cancelErr, before, after)
		}
	}
	if _, err := QueueEmailCaptures(ctx, "", "", captures, nil, due); err != nil {
		t.Fatal(err)
	}
	before := CountTotal()
	start := make(chan struct{})
	var workers sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() { defer workers.Done(); <-start; results <- processScheduledEmails(ctx, due) }()
	}
	close(start)
	workers.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if CountTotal() != before+2 {
		t.Fatal("rqlite workers duplicated or lost a scheduled batch")
	}
	before = CountTotal()
	for _, statement := range []string{
		`DROP TABLE ` + tenant("scheduled_emails"),
		`DELETE FROM ` + tenant("schemas") + ` WHERE Version = '4.20.0'`,
		fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version='4.20.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("reject_schedule_marker"), tenant("schemas")),
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted injected failure")
	}
	var tables, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tenant("scheduled_emails")).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("schemas") + ` WHERE Version='4.20.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || markers != 0 {
		t.Fatal("failed rqlite migration left a table or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER ` + tenant("reject_schedule_marker")); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil || CountTotal() != before {
		t.Fatalf("rqlite migration retry or data preservation failed: %v", err)
	}
}
