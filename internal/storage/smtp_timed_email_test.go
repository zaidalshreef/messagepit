package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func smtpTimedStandalone(t *testing.T) {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldIgnore := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.IgnoreDuplicateIDs
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "smtp-timed.db"), "", false, false, 0
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.IgnoreDuplicateIDs = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldIgnore
	})
}

func smtpTimedCapture(recipient, messageID string, due time.Time) TimedEmailCapture {
	return TimedEmailCapture{Due: due, Capture: EmailCapture{Body: []byte(fmt.Sprintf("From: sender@example.test\r\nTo: %s@example.test\r\nMessage-ID: <%s@example.test>\r\nSubject: Synthetic batch\r\n\r\nSynthetic body", recipient, messageID))}}
}

func requireSMTPQueue(t *testing.T, environment string, count, recipients int) []ScheduledEmail {
	t.Helper()
	items, err := ListScheduledEmails(context.Background(), environment)
	if err != nil || len(items) != count {
		t.Fatalf("queue has %d items, want %d: %v", len(items), count, err)
	}
	if count == 1 && items[0].Count != recipients {
		t.Fatalf("pending count is %d, want %d", items[0].Count, recipients)
	}
	return items
}

func TestSMTPTimedDuplicatePolicyAcrossReleaseAndRestart(t *testing.T) {
	smtpTimedStandalone(t)
	ctx := context.Background()
	first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	last := first.Add(time.Hour)
	batch := []TimedEmailCapture{
		smtpTimedCapture("immediate", "mixed", time.Time{}),
		smtpTimedCapture("first", "mixed", first),
		smtpTimedCapture("last", "mixed", last),
	}
	if id, err := StoreSMTPTimedCaptures(ctx, "", "", batch, nil, true); err != nil || id == "" {
		t.Fatalf("mixed acceptance failed: %v", err)
	}
	if CountTotal() != 1 {
		t.Fatal("immediate capture missing")
	}
	requireSMTPQueue(t, "", 1, 2)
	Close()
	config.IgnoreDuplicateIDs = false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, first); err != nil {
		t.Fatal(err)
	}
	items := requireSMTPQueue(t, "", 1, 1)
	if !items[0].Due.Equal(last) || CountTotal() != 2 {
		t.Fatal("first release did not advance the transaction")
	}
	if err := processScheduledEmails(ctx, last); err != nil {
		t.Fatal(err)
	}
	requireSMTPQueue(t, "", 0, 0)
	if CountTotal() != 3 {
		t.Fatal("a transaction suppressed its own later recipients")
	}
}

func TestSMTPTimedDuplicateDecisionIsPerTransaction(t *testing.T) {
	smtpTimedStandalone(t)
	ctx := context.Background()
	first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	last := first.Add(time.Hour)
	batch := []TimedEmailCapture{smtpTimedCapture("first", "duplicate", first), smtpTimedCapture("last", "duplicate", last)}
	for i := 0; i < 2; i++ {
		if id, err := StoreSMTPTimedCaptures(ctx, "", "", batch, nil, true); err != nil || id == "" {
			t.Fatalf("duplicate batch %d was not queued: %v", i, err)
		}
	}
	if err := processScheduledEmails(ctx, first); err != nil {
		t.Fatal(err)
	}
	requireSMTPQueue(t, "", 1, 1)
	if CountTotal() != 1 {
		t.Fatal("the duplicate transaction was not suppressed")
	}
	if err := processScheduledEmails(ctx, last); err != nil {
		t.Fatal(err)
	}
	requireSMTPQueue(t, "", 0, 0)
	if CountTotal() != 2 {
		t.Fatal("the accepted transaction did not finish exactly once")
	}
	batch[0].Due = time.Time{}
	if id, err := StoreSMTPTimedCaptures(ctx, "", "", batch, nil, true); err != nil || id != "" {
		t.Fatalf("previous duplicate did not suppress the entire mixed transaction: id=%q err=%v", id, err)
	}
	requireSMTPQueue(t, "", 0, 0)
	if CountTotal() != 2 {
		t.Fatal("suppressed transaction created a capture")
	}
}

func TestSMTPTimedEnqueueAndReleaseRollback(t *testing.T) {
	_, env, token := scheduledWorkspace(t, true)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	batch := []TimedEmailCapture{smtpTimedCapture("immediate", "rollback", time.Time{}), smtpTimedCapture("later", "rollback", due)}
	if _, err := db.Exec(`CREATE TRIGGER fail_smtp_pending BEFORE INSERT ON scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, token.ID, batch, nil, false); err == nil {
		t.Fatal("failed queue insert was accepted")
	}
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("failed queue insert left the immediate capture")
	}
	requireSMTPQueue(t, env, 0, 0)
	if _, err := db.Exec(`DROP TRIGGER fail_smtp_pending`); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_smtp_pending AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '%s'; END`, token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, token.ID, batch, nil, false); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("in-flight token revocation returned %v", err)
	}
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("token revocation left an immediate capture")
	}
	requireSMTPQueue(t, env, 0, 0)
	if _, err := ActiveServiceToken(ctx, token.ID); err != nil {
		t.Fatal("rollback did not restore the token")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_smtp_pending`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, token.ID, batch, nil, false); err != nil {
		t.Fatalf("enqueue did not recover: %v", err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_smtp_release BEFORE INSERT ON mailbox_data BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err == nil {
		t.Fatal("failed release was accepted")
	}
	requireSMTPQueue(t, env, 1, 1)
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 1 {
		t.Fatal("failed release changed the visible captures")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_smtp_release`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due.Add(scheduledRetryDelay)); err != nil {
		t.Fatal(err)
	}
	requireSMTPQueue(t, env, 0, 0)
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 2 {
		t.Fatal("release did not recover without duplicates")
	}
}

func TestSMTPTimedPayloadIsSafeForLegacyWorker(t *testing.T) {
	smtpTimedStandalone(t)
	batch := []TimedEmailCapture{smtpTimedCapture("one", "legacy", time.Now().Add(time.Hour)), smtpTimedCapture("two", "legacy", time.Now().Add(2*time.Hour))}
	id, err := StoreSMTPTimedCaptures(context.Background(), "", "", batch, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	var encoded string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, id).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var legacy struct {
		Captures      []EmailCapture `json:"captures"`
		UniqueCapture *EmailCapture  `json:"unique_capture"`
	}
	if err := json.Unmarshal([]byte(encoded), &legacy); err != nil || len(legacy.Captures) != 0 || legacy.UniqueCapture != nil {
		t.Fatal("previous worker could process a batch without the transaction policy")
	}
}

func TestSMTPTimedQueueLimitsRemainAtomic(t *testing.T) {
	_, env, _ := scheduledWorkspace(t, false)
	ctx := context.Background()
	due := time.Now().Add(time.Hour)
	batch := []TimedEmailCapture{smtpTimedCapture("now", "limit", time.Time{}), smtpTimedCapture("later", "limit", due)}
	insert := `INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES (?, ?, ?, ?, '', '', 1, '{}', ?)`
	for i := 0; i < MaxScheduledEmails; i++ {
		if _, err := db.Exec(insert, fmt.Sprintf("limit-%03d", i), env, time.Now().UnixMilli(), due.UnixMilli(), 2); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, "", batch, nil, false); !errors.Is(err, ErrScheduledEmailLimit) {
		t.Fatalf("queue count limit returned %v", err)
	}
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("queue count limit left an immediate capture")
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails WHERE ID = 'limit-000'`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, "", batch, nil, false); err != nil {
		t.Fatalf("queue did not recover below count limit: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(insert, "byte-limit", env, time.Now().UnixMilli(), due.UnixMilli(), MaxScheduledEmailBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, "", batch, nil, false); !errors.Is(err, ErrScheduledEmailLimit) {
		t.Fatalf("queue byte limit returned %v", err)
	}
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 1 {
		t.Fatal("queue byte limit left an immediate capture")
	}
}

func TestSMTPTimedCancellationAndWorkersAreAtomic(t *testing.T) {
	actor, env, _ := scheduledWorkspace(t, false)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	captures := []TimedEmailCapture{smtpTimedCapture("one", "race", due), smtpTimedCapture("two", "race", due)}
	count := func() int {
		t.Helper()
		items, err := ListEnvironmentMessages(env, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(items)
	}
	for i := 0; i < 10; i++ {
		id, err := StoreSMTPTimedCaptures(ctx, env, "", captures, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		before := count()
		start := make(chan struct{})
		canceled, processed := make(chan error, 1), make(chan error, 1)
		go func() { <-start; canceled <- CancelScheduledEmail(actor, env, id) }()
		go func() { <-start; processed <- processScheduledEmails(ctx, due) }()
		close(start)
		cancelErr, processErr := <-canceled, <-processed
		after := count()
		if processErr != nil || !(cancelErr == nil && after == before || errors.Is(cancelErr, ErrScheduledEmailNotFound) && after == before+2) {
			t.Fatalf("SQLite cancel/release race: cancel=%v process=%v before=%d after=%d", cancelErr, processErr, before, after)
		}
		requireSMTPQueue(t, env, 0, 0)
	}
	if _, err := StoreSMTPTimedCaptures(ctx, env, "", captures, nil, false); err != nil {
		t.Fatal(err)
	}
	before := count()
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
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
	if count() != before+2 {
		t.Fatal("SQLite workers duplicated or lost SMTP batch recipients")
	}
	requireSMTPQueue(t, env, 0, 0)
}
