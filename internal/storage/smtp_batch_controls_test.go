package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSMTPBatchControlsPreserveLaterRecipients(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			var env, tokenID string
			var batch ScheduledEmailBatch
			var err error
			if mode == "standalone" {
				smtpTimedStandalone(t)
				batch, err = CreateScheduledEmailBatch(ctx, "", "")
			} else {
				var token ServiceToken
				_, env, token, batch = scheduledBatchFixture(t, mode == "local")
				tokenID = token.ID
			}
			if err != nil {
				t.Fatal(err)
			}
			first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
			last := first.Add(time.Hour)
			captures := []TimedEmailCapture{smtpTimedCapture("first", "controlled", first), smtpTimedCapture("last", "controlled", last)}
			id, err := StoreSMTPTimedCapturesInBatch(ctx, env, tokenID, batch.ID, captures, nil, mode == "standalone", false)
			if err != nil || id == "" {
				t.Fatalf("queue SMTP batch: %v", err)
			}
			items := requireSMTPQueue(t, env, 1, 2)
			if items[0].BatchID != batch.ID {
				t.Fatal("batch ID missing from queue")
			}
			var encoded string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, id).Scan(&encoded); err != nil {
				t.Fatal(err)
			}
			var prior struct {
				Captures  []EmailCapture      `json:"captures"`
				SMTPTimed *scheduledSMTPTimed `json:"smtp_timed"`
				Batch     struct {
					Captures []EmailCapture `json:"captures"`
				} `json:"batch"`
			}
			if json.Unmarshal([]byte(encoded), &prior) != nil || len(prior.Captures) != 0 || prior.SMTPTimed != nil || len(prior.Batch.Captures) != 0 {
				t.Fatal("older worker could release controlled SMTP work")
			}
			if err := CreateScheduledEmailBatchControl(ctx, env, tokenID, batch.ID, "cancel"); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(ctx, first); err != nil {
				t.Fatal(err)
			}
			items = requireSMTPQueue(t, env, 1, 1)
			if !items[0].Due.Equal(last) {
				t.Fatal("cancel discarded a later recipient")
			}
			if err := DeleteScheduledEmailBatchControl(ctx, env, tokenID, batch.ID); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(ctx, last); err != nil {
				t.Fatal(err)
			}
			requireSMTPQueue(t, env, 0, 0)
			if mode == "standalone" {
				if CountTotal() != 1 {
					t.Fatalf("expected one remaining capture, got %d", CountTotal())
				}
			} else if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 1 {
				t.Fatalf("expected one remaining scoped capture: %v", err)
			}
		})
	}
}

func TestSMTPBatchClearAfterDelayedWorker(t *testing.T) {
	for _, status := range []string{"cancel", "pause"} {
		t.Run(status, func(t *testing.T) {
			_, env, token, batch := scheduledBatchFixture(t, true)
			ctx := context.Background()
			first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
			last := first.Add(time.Hour)
			captures := []TimedEmailCapture{smtpTimedCapture("first", "delayed", first), smtpTimedCapture("last", "delayed", last)}
			id, err := StoreSMTPTimedCapturesInBatch(ctx, env, token.ID, batch.ID, captures, nil, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := CreateScheduledEmailBatchControl(ctx, env, token.ID, batch.ID, status); err != nil {
				t.Fatal(err)
			}
			var encoded string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, id).Scan(&encoded); err != nil {
				t.Fatal(err)
			}
			var payload scheduledPayload
			if err := json.Unmarshal([]byte(encoded), &payload); err != nil {
				t.Fatal(err)
			}
			oldDue := time.Now().Add(-time.Hour)
			if status == "pause" {
				oldDue = time.Now().Add(-scheduledEmailPauseExpiry - time.Hour)
			}
			payload.Batch.SMTPTimed.Items[0].Due = oldDue.UnixMilli()
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ?, Payload = ?, Size = ? WHERE ID = ?`, oldDue.UnixMilli(), string(data), len(data), id); err != nil {
				t.Fatal(err)
			}
			// The worker has not run: clearing must discard only the first recipient.
			if err := DeleteScheduledEmailBatchControl(ctx, env, token.ID, batch.ID); err != nil {
				t.Fatal(err)
			}
			items := requireSMTPQueue(t, env, 1, 1)
			if !items[0].Due.Equal(last) {
				t.Fatal("clear discarded a later recipient")
			}
			if err := processScheduledEmails(ctx, last); err != nil {
				t.Fatal(err)
			}
			if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 1 {
				t.Fatalf("expected exactly one remaining capture: %v", err)
			}
		})
	}
}

func TestSMTPBatchSharesJSONControlsAndRejectsImmediateWork(t *testing.T) {
	_, env, token, batch := scheduledBatchFixture(t, true)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, batchTimedCapture(due), nil, false); err != nil {
		t.Fatal(err)
	}
	smtp := []TimedEmailCapture{smtpTimedCapture("first", "shared", due)}
	if _, err := StoreSMTPTimedCapturesInBatch(ctx, env, token.ID, batch.ID, smtp, nil, false, false); err != nil {
		t.Fatal(err)
	}
	if err := CreateScheduledEmailBatchControl(ctx, env, token.ID, batch.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	items, err := ListScheduledEmails(ctx, env)
	if err != nil || len(items) != 2 || items[0].BatchID != batch.ID || items[1].BatchID != batch.ID || items[0].BatchStatus != "pause" || items[1].BatchStatus != "pause" {
		t.Fatal("JSON and SMTP did not share the batch control")
	}
	immediate := []TimedEmailCapture{smtpTimedCapture("now", "rejected", time.Time{}), smtpTimedCapture("later", "rejected", due)}
	if _, err := StoreSMTPTimedCapturesInBatch(ctx, env, token.ID, batch.ID, immediate, nil, false, false); !errors.Is(err, ErrScheduledEmailBatchConflict) {
		t.Fatalf("paused mixed request: %v", err)
	}
	if messages, _ := ListEnvironmentMessages(env, 0, 0, 10); len(messages) != 0 {
		t.Fatal("paused mixed request captured a message")
	}
	if err := processScheduledEmails(ctx, due); err != nil {
		t.Fatal(err)
	}
	if messages, _ := ListEnvironmentMessages(env, 0, 0, 10); len(messages) != 0 {
		t.Fatal("paused group released")
	}
	if err := DeleteScheduledEmailBatchControl(ctx, env, token.ID, batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err != nil {
		t.Fatal(err)
	}
	if messages, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(messages) != 2 {
		t.Fatalf("resumed shared group: %v", err)
	}
}

func TestSMTPBatchControlClearFailsClosedOnCorruptionAndRollsBack(t *testing.T) {
	_, env, token, batch := scheduledBatchFixture(t, true)
	ctx := context.Background()
	first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	last := first.Add(time.Hour)
	captures := []TimedEmailCapture{smtpTimedCapture("first", "corrupt", first), smtpTimedCapture("last", "corrupt", last)}
	id, err := StoreSMTPTimedCapturesInBatch(ctx, env, token.ID, batch.ID, captures, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateScheduledEmailBatchControl(ctx, env, token.ID, batch.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	var encoded string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, id).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var payload scheduledPayload
	if err := json.Unmarshal([]byte(encoded), &payload); err != nil {
		t.Fatal(err)
	}
	oldDue := time.Now().Add(-time.Hour).UnixMilli()
	payload.Batch.SMTPTimed.Items[0].Due = oldDue
	valid, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ?, Payload = ?, Size = ? WHERE ID = ?`, oldDue, "{broken", len("{broken"), id); err != nil {
		t.Fatal(err)
	}
	if err := DeleteScheduledEmailBatchControl(ctx, env, token.ID, batch.ID); !errors.Is(err, ErrInvalidScheduledEmail) {
		t.Fatalf("corrupt payload returned %v", err)
	}
	if state, err := ReadScheduledEmailBatch(ctx, env, token.ID, batch.ID); err != nil || state.Status != "cancel" {
		t.Fatal("corrupt control was cleared")
	}
	if _, err := db.Exec(`UPDATE scheduled_emails SET Payload = ?, Size = ? WHERE ID = ?`, string(valid), len(valid), id); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER change_batch_during_trim AFTER UPDATE ON scheduled_emails BEGIN UPDATE scheduled_email_batches SET Status = 'pause' WHERE ID = '%s'; END`, batch.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if err := DeleteScheduledEmailBatchControl(ctx, env, token.ID, batch.ID); !errors.Is(err, ErrScheduledEmailBatchConflict) {
		t.Fatalf("changed control returned %v", err)
	}
	if state, err := ReadScheduledEmailBatch(ctx, env, token.ID, batch.ID); err != nil || state.Status != "cancel" {
		t.Fatal("failed clear did not roll back batch state")
	}
	var after string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, id).Scan(&after); err != nil || after != string(valid) {
		t.Fatal("failed clear did not roll back queue trimming")
	}
	if _, err := db.Exec(`DROP TRIGGER change_batch_during_trim`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteScheduledEmailBatchControl(ctx, env, token.ID, batch.ID); err != nil {
		t.Fatal(err)
	}
	if items := requireSMTPQueue(t, env, 1, 1); !items[0].Due.Equal(last) {
		t.Fatal("clear did not recover after rollback")
	}
}

func TestSMTPBatchReleaseAndPauseAreAtomic(t *testing.T) {
	actor, env, token, batch := scheduledBatchFixture(t, false)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	for i := 0; i < 5; i++ {
		if i > 0 {
			if err := DeleteScheduledEmailBatchControl(ctx, env, token.ID, batch.ID); err != nil {
				t.Fatal(err)
			}
		}
		inputs := []TimedEmailCapture{smtpTimedCapture("first", fmt.Sprintf("race-%d", i), due), smtpTimedCapture("second", fmt.Sprintf("race-%d", i), due)}
		if _, err := StoreSMTPTimedCapturesInBatch(ctx, env, token.ID, batch.ID, inputs, nil, false, false); err != nil {
			t.Fatal(err)
		}
		before, err := ListEnvironmentMessages(env, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		wg.Add(2)
		go func() { defer wg.Done(); <-start; errs <- processScheduledEmails(ctx, due) }()
		go func() {
			defer wg.Done()
			<-start
			errs <- CreateScheduledEmailBatchControl(ctx, env, token.ID, batch.ID, "pause")
		}()
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		after, err := ListEnvironmentMessages(env, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		delta := len(after) - len(before)
		if delta != 0 && delta != 2 {
			t.Fatalf("pause race partially captured %d recipients", delta)
		}
		items, err := ListScheduledEmails(ctx, env)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.BatchID == batch.ID {
				if item.BatchStatus != "pause" || item.Count != 2 {
					t.Fatal("pause race left invalid pending work")
				}
				if err := CancelScheduledEmail(actor, env, item.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// The first recipient has passed while cancellation was active. The later
// recipient must still participate in the cutoff check after simulated trim.
func assertSMTPBatchCutoffAfterDiscard(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	batch, err := CreateScheduledEmailBatch(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Now().Add(time.Hour)
	last := first.Add(time.Hour)
	items := []TimedEmailCapture{smtpTimedCapture("first", "cutoff", first), smtpTimedCapture("last", "cutoff", last)}
	id, err := StoreSMTPTimedCapturesInBatch(ctx, "", "", batch.ID, items, nil, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateScheduledEmailBatchControl(ctx, "", "", batch.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	var encoded string
	if err := db.QueryRow(`SELECT Payload FROM `+tenant("scheduled_emails")+` WHERE ID = ?`, id).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var payload scheduledPayload
	if err := json.Unmarshal([]byte(encoded), &payload); err != nil {
		t.Fatal(err)
	}
	oldDue := time.Now().Add(-time.Hour).UnixMilli()
	payload.Batch.SMTPTimed.Items[0].Due = oldDue
	payload.Batch.SMTPTimed.Items[1].Due = time.Now().Add(5 * time.Minute).UnixMilli()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("scheduled_emails")+` SET Due = ?, Payload = ?, Size = ? WHERE ID = ?`, oldDue, string(data), len(data), id); err != nil {
		t.Fatal(err)
	}
	if err := UpdateScheduledEmailBatchControl(ctx, "", "", batch.ID, "pause"); !errors.Is(err, ErrScheduledEmailBatchTooLate) {
		t.Fatalf("remaining recipient within cutoff: got %v, want too late", err)
	}
	if state, err := ReadScheduledEmailBatch(ctx, "", "", batch.ID); err != nil || state.Status != "cancel" {
		t.Fatal("rejected cutoff changed the batch state")
	}
	var after string
	if err := db.QueryRow(`SELECT Payload FROM `+tenant("scheduled_emails")+` WHERE ID = ?`, id).Scan(&after); err != nil || after != string(data) {
		t.Fatal("rejected cutoff retained a partial queue change")
	}
	payload.Batch.SMTPTimed.Items[1].Due = time.Now().Add(20 * time.Minute).UnixMilli()
	data, err = json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("scheduled_emails")+` SET Payload = ?, Size = ? WHERE ID = ?`, string(data), len(data), id); err != nil {
		t.Fatal(err)
	}
	if err := UpdateScheduledEmailBatchControl(ctx, "", "", batch.ID, "pause"); err != nil {
		t.Fatalf("later recipient did not recover: %v", err)
	}
	queued := requireSMTPQueue(t, "", 1, 1)
	if queued[0].BatchStatus != "pause" || queued[0].Due.UnixMilli() != payload.Batch.SMTPTimed.Items[1].Due {
		t.Fatal("recovered transition did not retain the later recipient")
	}
}

func TestSMTPBatchCutoffAfterDiscard(t *testing.T) {
	smtpTimedStandalone(t)
	assertSMTPBatchCutoffAfterDiscard(t)
}
