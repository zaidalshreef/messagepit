package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
)

func scheduledBatchFixture(t *testing.T, local bool) (context.Context, string, ServiceToken, ScheduledEmailBatch) {
	t.Helper()
	actor, env, token := scheduledWorkspace(t, local)
	item, err := CreateScheduledEmailBatch(actor, env, token.ID)
	if err != nil || item.ID == "" || item.Status != "" || item.Expires.Sub(item.Created) != scheduledEmailBatchValidity {
		t.Fatalf("issue batch: %#v, %v", item, err)
	}
	return actor, env, token, item
}

func batchTimedCapture(due time.Time) []TimedEmailCapture {
	return []TimedEmailCapture{{Capture: scheduledFixtureCapture()[0], Due: due}}
}

func TestScheduledEmailBatchLifecycle(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("local=%v", local), func(t *testing.T) {
			actor, env, token, batch := scheduledBatchFixture(t, local)
			ctx := context.Background()
			due := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
			for _, at := range []time.Time{due, due.Add(time.Hour)} {
				if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, batchTimedCapture(at), nil, false); err != nil {
					t.Fatalf("queue batch: %v", err)
				}
			}
			list, err := ListScheduledEmails(ctx, env)
			if err != nil || len(list) != 2 || list[0].BatchID != batch.ID || list[0].BatchStatus != "" {
				t.Fatalf("batch is not visible in scheduled list: %#v, %v", list, err)
			}
			var payload string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, list[0].ID).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			var oldWorker struct {
				Captures []EmailCapture `json:"captures"`
			}
			if json.Unmarshal([]byte(payload), &oldWorker) != nil || len(oldWorker.Captures) != 0 {
				t.Fatal("old worker could release a controlled batch")
			}
			if err := CreateScheduledEmailBatchControl(actor, env, token.ID, batch.ID, "pause"); err != nil {
				t.Fatalf("pause: %v", err)
			}
			if err := CreateScheduledEmailBatchControl(actor, env, token.ID, batch.ID, "cancel"); !errors.Is(err, ErrScheduledEmailBatchConflict) {
				t.Fatalf("duplicate control: %v", err)
			}
			list, err = ListScheduledEmails(ctx, env)
			if err != nil || len(list) != 2 || list[0].BatchStatus != "pause" || list[1].BatchStatus != "pause" {
				t.Fatal("paused state missing from queue snapshot")
			}
			if err := processScheduledEmails(ctx, due.Add(2*time.Hour)); err != nil {
				t.Fatal(err)
			}
			if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 0 {
				t.Fatal("paused batch was captured")
			}
			if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, batchTimedCapture(time.Time{}), nil, false); !errors.Is(err, ErrScheduledEmailBatchConflict) {
				t.Fatalf("paused batch accepted immediate work: %v", err)
			}
			if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, batchTimedCapture(due.Add(2*time.Hour)), nil, false); err != nil {
				t.Fatalf("paused batch rejected future work: %v", err)
			}
			if err := CompareAndSetScheduledEmailBatchControl(actor, env, token.ID, batch.ID, "cancel", ""); !errors.Is(err, ErrScheduledEmailBatchConflict) {
				t.Fatalf("stale control update was accepted: %v", err)
			}
			if err := DeleteScheduledEmailBatchControl(actor, env, token.ID, batch.ID); err != nil {
				t.Fatalf("resume: %v", err)
			}
			if err := processScheduledEmails(ctx, due.Add(3*time.Hour)); err != nil {
				t.Fatal(err)
			}
			if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 3 {
				t.Fatalf("resumed batch captured %d messages", len(captures))
			}
			if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 0 {
				t.Fatal("released group remained queued")
			}
		})
	}
}

func TestScheduledEmailBatchDiscardAndNoResurrection(t *testing.T) {
	for _, status := range []string{"pause", "cancel"} {
		t.Run(status, func(t *testing.T) {
			actor, env, token, batch := scheduledBatchFixture(t, false)
			ctx := context.Background()
			due := time.Now().UTC().Add(time.Hour)
			if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, batchTimedCapture(due), nil, false); err != nil {
				t.Fatal(err)
			}
			if err := CreateScheduledEmailBatchControl(actor, env, token.ID, batch.ID, status); err != nil {
				t.Fatal(err)
			}
			oldDue := time.Now().Add(-time.Hour)
			if status == "pause" {
				oldDue = time.Now().Add(-scheduledEmailPauseExpiry - time.Hour)
			}
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE BatchID = ?`, oldDue.UnixMilli(), batch.ID); err != nil {
				t.Fatal(err)
			}
			// Clear before the worker runs; expired/cancelled rows must not revive.
			if err := DeleteScheduledEmailBatchControl(actor, env, token.ID, batch.ID); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
			if list, _ := ListScheduledEmails(ctx, env); len(list) != 0 {
				t.Fatal("expired or cancelled row remained")
			}
			if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 0 {
				t.Fatal("expired or cancelled row was captured")
			}
		})
	}
}

func TestScheduledEmailBatchAtomicMixedAndScope(t *testing.T) {
	actor, env, token, batch := scheduledBatchFixture(t, true)
	ctx := context.Background()
	viewer, _, err := IssueServiceToken(ctx, env, "batch viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadScheduledEmailBatch(ctx, env, viewer.ID, batch.ID); err != nil {
		t.Fatalf("viewer could not read batch: %v", err)
	}
	if err := CreateScheduledEmailBatchControl(ctx, env, viewer.ID, batch.ID, "pause"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("viewer changed a batch: %v", err)
	}
	group, _ := CreateGroup(ctx, "Other group")
	project, _ := CreateProject(ctx, group.ID, "Other project")
	environments, _ := ListProjectEnvironments(ctx, project.ID)
	other, _, err := IssueServiceToken(ctx, environments[0].ID, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadScheduledEmailBatch(ctx, other.EnvironmentID, other.ID, batch.ID); !errors.Is(err, ErrScheduledEmailBatchNotFound) {
		t.Fatalf("batch crossed environments: %v", err)
	}
	due := time.Now().Add(time.Hour)
	inputs := []TimedEmailCapture{{Capture: scheduledFixtureCapture()[0]}, {Capture: scheduledFixtureCapture()[0], Due: due}}
	if _, err := db.Exec(`CREATE TRIGGER reject_grouped_schedule BEFORE INSERT ON scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, inputs, nil, false); err == nil {
		t.Fatal("expected enqueue failure")
	}
	if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 0 {
		t.Fatal("failed grouped enqueue left immediate capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_grouped_schedule`); err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesInBatch(ctx, env, token.ID, batch.ID, inputs, nil, false); err != nil {
		t.Fatal(err)
	}
	if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 1 {
		t.Fatal("mixed immediate work was not captured")
	}
	if list, _ := ListScheduledEmails(ctx, env); len(list) != 1 || list[0].BatchID != batch.ID {
		t.Fatal("mixed future work was not queued")
	}
	if _, err := db.Exec(`CREATE TRIGGER revoke_batch_writer AFTER UPDATE ON scheduled_email_batches BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '` + token.ID + `'; END`); err != nil {
		t.Fatal(err)
	}
	if err := CreateScheduledEmailBatchControl(actor, env, token.ID, batch.ID, "pause"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked control returned %v", err)
	}
	if got, err := ReadScheduledEmailBatch(ctx, env, token.ID, batch.ID); err != nil || got.Status != "" {
		t.Fatal("revoked mutation or token rollback failed")
	}
}

func TestScheduledEmailBatchControlRace(t *testing.T) {
	actor, env, token, batch := scheduledBatchFixture(t, false)
	due := time.Now().Add(time.Hour)
	if err := StoreTimedEmailCapturesInBatch(actor, env, token.ID, batch.ID, batchTimedCapture(due), nil, false); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, status := range []string{"pause", "cancel"} {
		wg.Add(1)
		go func(status string) {
			defer wg.Done()
			<-start
			results <- CompareAndSetScheduledEmailBatchControl(actor, env, token.ID, batch.ID, "", status)
		}(status)
	}
	close(start)
	wg.Wait()
	close(results)
	passed, conflicts := 0, 0
	for err := range results {
		if err == nil {
			passed++
		} else if errors.Is(err, ErrScheduledEmailBatchConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || conflicts != 1 {
		t.Fatalf("control race: %d success, %d conflict", passed, conflicts)
	}
}

func TestScheduledEmailBatchOrphanAndCorruptFailClosed(t *testing.T) {
	for _, defect := range []string{"missing", "invalid-status", "invalid-expiry", "nonnumeric-created"} {
		t.Run(defect, func(t *testing.T) {
			actor, env, token, batch := scheduledBatchFixture(t, false)
			due := time.Now().Add(time.Hour)
			if err := StoreTimedEmailCapturesInBatch(actor, env, token.ID, batch.ID, batchTimedCapture(due), nil, false); err != nil {
				t.Fatal(err)
			}
			if defect == "missing" {
				if _, err := db.Exec(`DELETE FROM scheduled_email_batches WHERE ID = ?`, batch.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := db.Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
					t.Fatal(err)
				}
				statement := `UPDATE scheduled_email_batches SET Status = 'corrupt' WHERE ID = ?`
				if defect == "invalid-expiry" {
					statement = `UPDATE scheduled_email_batches SET Expires = 1 WHERE ID = ?`
				} else if defect == "nonnumeric-created" {
					statement = `UPDATE scheduled_email_batches SET Created = 'not-a-time' WHERE ID = ?`
				}
				if _, err := db.Exec(statement, batch.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`PRAGMA ignore_check_constraints = OFF`); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := ListScheduledEmails(actor, env); !errors.Is(err, ErrInvalidScheduledEmail) {
				t.Fatalf("invalid batch appeared active: %v", err)
			}
			if err := processScheduledEmails(actor, due); !errors.Is(err, ErrInvalidScheduledEmail) {
				t.Fatalf("invalid batch was not reported: %v", err)
			}
			if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 0 {
				t.Fatal("invalid batch released a capture")
			}
			if defect == "missing" {
				if _, err := db.Exec(`INSERT INTO scheduled_email_batches (ID, EnvironmentID, Created, Expires, Status) VALUES (?, ?, ?, ?, '')`, batch.ID, env, batch.Created.UnixMilli(), batch.Expires.UnixMilli()); err != nil {
					t.Fatal(err)
				}
			} else if _, err := db.Exec(`UPDATE scheduled_email_batches SET Status = '', Created = ?, Expires = ? WHERE ID = ?`, batch.Created.UnixMilli(), batch.Expires.UnixMilli(), batch.ID); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(actor, due.Add(scheduledRetryDelay)); err != nil {
				t.Fatalf("restored batch did not recover: %v", err)
			}
			if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 1 {
				t.Fatal("restored batch did not capture its message")
			}
		})
	}
}

func TestScheduledEmailBatchCorruptDateDoesNotStarveOtherWork(t *testing.T) {
	actor, env, token, batch := scheduledBatchFixture(t, false)
	due := time.Now().Add(time.Hour)
	if err := StoreTimedEmailCapturesInBatch(actor, env, token.ID, batch.ID, batchTimedCapture(due), nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueEmailCaptures(actor, env, token.ID, scheduledFixtureCapture(), nil, due.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scheduled_email_batches SET Created = 'not-a-time' WHERE ID = ?`, batch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA ignore_check_constraints = OFF`); err != nil {
		t.Fatal(err)
	}
	now := due.Add(2 * time.Second)
	if err := processScheduledEmails(actor, now); !errors.Is(err, ErrInvalidScheduledEmail) {
		t.Fatalf("invalid batch was not reported: %v", err)
	}
	if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 1 {
		t.Fatal("corrupt batch prevented unrelated scheduled work")
	}
	if _, err := db.Exec(`UPDATE scheduled_email_batches SET Created = ? WHERE ID = ?`, batch.Created.UnixMilli(), batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(actor, now.Add(scheduledRetryDelay)); err != nil {
		t.Fatalf("corrected batch did not recover: %v", err)
	}
	if captures, _ := ListEnvironmentMessages(env, 0, 0, 10); len(captures) != 2 {
		t.Fatal("corrected batch was not captured")
	}
}

func TestScheduledEmailBatchExpiryAndCutoff(t *testing.T) {
	actor, env, token, batch := scheduledBatchFixture(t, false)
	due := time.Now().Add(5 * time.Minute)
	if err := StoreTimedEmailCapturesInBatch(actor, env, token.ID, batch.ID, batchTimedCapture(due), nil, false); err != nil {
		t.Fatal(err)
	}
	if err := CreateScheduledEmailBatchControl(actor, env, token.ID, batch.ID, "pause"); !errors.Is(err, ErrScheduledEmailBatchTooLate) {
		t.Fatalf("late pause returned %v", err)
	}
	old := time.Now().Add(-11 * 24 * time.Hour)
	if _, err := db.Exec(`UPDATE scheduled_email_batches SET Created = ?, Expires = ? WHERE ID = ?`, old.UnixMilli(), old.Add(scheduledEmailBatchValidity).UnixMilli(), batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesInBatch(actor, env, token.ID, batch.ID, batchTimedCapture(time.Time{}), nil, false); !errors.Is(err, ErrScheduledEmailBatchExpired) {
		t.Fatalf("expired batch accepted new work: %v", err)
	}
	if _, err := CreateScheduledEmailBatch(actor, env, token.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadScheduledEmailBatch(actor, env, token.ID, batch.ID); err != nil {
		t.Fatalf("expired batch with pending work was removed: %v", err)
	}
}
