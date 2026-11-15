package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
)

func statusSimulationFixture(t *testing.T) (context.Context, SMSMessage, SMSCallbackJob) {
	t.Helper()
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "status-simulation.db"))
	oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
	config.OpenWorkspace, config.LocalAuth = true, false
	t.Cleanup(func() { config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal })
	setup("")
	t.Cleanup(Close)
	id, err := StoreTwilioSMS(context.Background(), LegacyEnvironmentID, nil, "", false, SMSMessage{From: "a", To: "b", Body: "private", AccountSID: "account"})
	if err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil {
		t.Fatal(err)
	}
	event := syntheticSMSCallbackEvent(id, "queued")
	event.Origin = SMSCallbackOriginOpen
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{event}}
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	return actor, message, job
}

func completeStatusSimulation(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	claimed, err := ClaimSMSCallbackJob(ctx, id, time.Now().Add(time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("claim failed: %v", err)
	}
	if err := MarkSMSCallbackRunning(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	attempt := SMSCallbackAttempt{Status: "queued", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}
	if done, err := RecordSMSCallbackAttempt(ctx, claimed, attempt, false, time.Now()); err != nil || !done {
		t.Fatalf("completion failed: %v", err)
	}
}

func TestSimulatedSMSStatusRejectsScheduledRecordAtWrite(t *testing.T) {
	ctx, stale, job := statusSimulationFixture(t)
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ? WHERE ID = ?`, time.Now().Add(time.Hour).UnixMilli(), stale.ID); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, stale, job); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("stale manual status request returned %v", err)
	}
	var jobs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("manual simulation queued work for a scheduled record")
	}
}

func TestSimulatedSMSStatusRechecksServiceAtWrite(t *testing.T) {
	ctx, stale, job := statusSimulationFixture(t)
	const service = "MG0123456789abcdef0123456789abcdef"
	if _, err := db.Exec(`UPDATE sms_mailbox SET MessagingServiceSID = ? WHERE ID = ?`, service, stale.ID); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, stale, job); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("stale service identity returned %v", err)
	}
	message, err := GetSMS(stale.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("missing service identity returned %v", err)
	}
	params, err := url.ParseQuery(job.Events[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	params.Set("MessagingServiceSid", service)
	job.Events[0].Body = params.Encode()
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("matching service identity did not recover: %v", err)
	}
}

func TestSimulatedSMSStatusRechecksMMSModeAtWrite(t *testing.T) {
	ctx, stale, job := statusSimulationFixture(t)
	if _, err := db.Exec(`UPDATE sms_mailbox SET ForcedMMS = 1 WHERE ID = ?`, stale.ID); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, stale, job); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("stale MMS mode returned %v", err)
	}
}

func TestSimulatedSMSStatusAtomicConflictRollbackAndHistory(t *testing.T) {
	ctx, message, job := statusSimulationFixture(t)
	// Parallel requests serialize: only one may create the durable sequence.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job)
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrSMSCallbackInProgress) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("got %d successes and %d conflicts", successes, conflicts)
	}
	current, previous, err := ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, message.ID)
	if err != nil || current == nil || current.State != CallbackPending || len(previous) != 0 {
		t.Fatalf("pending activity incorrect: %+v %+v %v", current, previous, err)
	}
	completeStatusSimulation(t, ctx, message.ID)
	// A rejected archive or job insert must leave the terminal report untouched.
	for _, failure := range []struct{ name, table string }{{"reject_archive", "sms_callback_history"}, {"reject_job", "sms_callback_jobs"}} {
		if _, err := db.Exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s BEGIN SELECT RAISE(IGNORE); END`, failure.name, failure.table)); err != nil {
			t.Fatal(err)
		}
		if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); err == nil {
			t.Fatalf("%s accepted incomplete transaction", failure.name)
		}
		current, previous, err = ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, message.ID)
		if err != nil || current == nil || current.State != CallbackCompleted || len(current.Attempts) != 1 || len(previous) != 0 {
			t.Fatalf("%s did not roll back: %+v %+v %v", failure.name, current, previous, err)
		}
		if _, err := db.Exec(`DROP TRIGGER ` + failure.name); err != nil {
			t.Fatal(err)
		}
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	current, previous, err = ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, message.ID)
	if err != nil || current == nil || current.State != CallbackPending || len(previous) != 1 || previous[0].State != CallbackCompleted {
		t.Fatalf("archived activity incorrect: %+v %+v %v", current, previous, err)
	}
	completeStatusSimulation(t, ctx, message.ID)
	for range 22 {
		if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); err != nil {
			t.Fatal(err)
		}
		completeStatusSimulation(t, ctx, message.ID)
	}
	current, previous, err = ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, message.ID)
	if err != nil || current.State != CallbackCompleted || len(previous) != maxSMSCallbackHistory {
		t.Fatalf("history bound incorrect: %d %v", len(previous), err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_history`).Scan(&count); err != nil || count != maxSMSCallbackHistory {
		t.Fatalf("stored history not bounded: %d %v", count, err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_prune BEFORE DELETE ON sms_callback_history BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); err == nil {
		t.Fatal("queue succeeded despite skipped history pruning")
	}
	current, previous, err = ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, message.ID)
	if err != nil || current == nil || current.State != CallbackCompleted || len(previous) != maxSMSCallbackHistory {
		t.Fatal("failed pruning did not preserve the prior activity")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_prune`); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("queue did not recover after pruning was restored: %v", err)
	}
	completeStatusSimulation(t, ctx, message.ID)
	other, history, err := ReadSMSCallbackActivity(ctx, "other", message.ID)
	if err != nil || other != nil || len(history) != 0 {
		t.Fatal("history leaked across environments")
	}
	if err := DeleteEnvironmentRecord(ctx, "sms", message.ID, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_history`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("history survived capture deletion: %d %v", count, err)
	}
}

func TestSimulatedSMSStatusRejectsStaleOwnershipAndRevokedWriter(t *testing.T) {
	ctx, message, job := statusSimulationFixture(t)
	changed := message
	changed.To = "different"
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, changed, job); err == nil {
		t.Fatal("mismatched snapshot accepted")
	}
	token, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	job.TokenID = token.ID
	job.Events[0].Origin = SMSCallbackOriginService
	if err := RevokeServiceToken(ctx, LegacyEnvironmentID, token.ID); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(service, LegacyEnvironmentID, message, job); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked writer accepted: %v", err)
	}
	report, history, err := ReadSMSCallbackActivity(ctx, LegacyEnvironmentID, message.ID)
	if err != nil || report != nil || len(history) != 0 {
		t.Fatal("revoked writer left callback data")
	}
	job.TokenID = ""
	job.Events[0].Origin = SMSCallbackOriginOpen
	if _, err := db.Exec(`INSERT INTO sms_callback_reports (RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, 'pending', '[]', 1)`, message.ID, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	if err := QueueSimulatedSMSStatus(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrSMSCallbackInProgress) {
		t.Fatalf("orphan pending report overwritten: %v", err)
	}
}
