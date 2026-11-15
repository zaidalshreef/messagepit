package storage

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestSMSQueueSettingsSnapshotRollsBack(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "queue-snapshot.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("queue_snapshot")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic queue snapshot")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("environment unavailable")
	}
	env := envs[0].ID
	token, _, err := IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := smsQueueSettingsKey(env)
	if _, err := db.Exec(`INSERT INTO `+tenant("settings")+` (Key, Value) VALUES (?, ?)`, key, `{"hold_seconds":2,"default_validity_seconds":1}`); err != nil {
		t.Fatal(err)
	}
	message := SMSMessage{From: "sender", To: "recipient", Body: "synthetic", AccountSID: "ACsynthetic", QueueOptions: &SMSQueueOptions{ValiditySeconds: 1, HoldMilliseconds: 2000, CheckSettings: true}}
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := StoreQueuedTwilioSMS(ctx, env, &token, "", message, id, nil); got != "" || !errors.Is(err, ErrSMSQueueSettingsChanged) {
		t.Fatalf("stale settings accepted: %q %v", got, err)
	}
	if stats, err := GetSMSMailboxStats(); err != nil || stats.Total != 0 {
		t.Fatal("stale setting created a capture")
	}
	_, raw, present, err := LoadManagedSMSQueueSettings(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	message.QueueOptions.SettingsValue, message.QueueOptions.SettingsPresent = raw, present
	if _, err := StoreQueuedTwilioSMS(ctx, env, &token, "queue-flow", message, id, nil); err != nil {
		t.Fatalf("current setting rejected: %v", err)
	}
	captured, err := GetSMS(id)
	if err != nil || captured.Queue == nil || captured.Queue.State != "queued" || captured.Queue.ValiditySeconds != 1 {
		t.Fatal("validated snapshot was not stored")
	}
	entered := time.Now().Add(-3 * time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET QueueState = json_set(QueueState, '$.entered_at', ?, '$.deadline', ?, '$.ready_at', ?), ScheduledWorkNext = ? WHERE ID = ?`, entered, entered+1000, entered+2000, entered+1000, id); err != nil {
		t.Fatal(err)
	}
	updates, unsubscribe, err := scopedevents.Subscribe(env)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	start := make(chan struct{})
	claims := make(chan *ClaimedScheduledSMSWork, 20)
	errs := make(chan error, 20)
	var workers sync.WaitGroup
	for range 20 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			claim, err := ClaimScheduledSMSWork(ctx, time.Now())
			claims <- claim
			errs <- err
		}()
	}
	close(start)
	workers.Wait()
	close(claims)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var winner *ClaimedScheduledSMSWork
	for claim := range claims {
		if claim != nil {
			if winner != nil {
				t.Fatal("multiple workers chose a queue outcome")
			}
			winner = claim
		}
	}
	if winner == nil || winner.Queue == nil || winner.Queue.State != "expired" || winner.Queue.ErrorCode != 30036 {
		t.Fatal("concurrent queue decision did not expire")
	}
	select {
	case <-updates:
	default:
		t.Fatal("queue decision did not notify the environment")
	}
	if err := FinishScheduledSMSWork(ctx, winner, time.Now()); err != nil {
		t.Fatal(err)
	}
	captured, err = GetSMS(id)
	if err != nil || captured.Queue == nil || captured.Queue.State != "expired" {
		t.Fatal("queue outcome was lost after work compaction")
	}
	listed, err := ListEnvironmentSMS(env, 0, 10)
	if err != nil || len(listed) != 1 || listed[0].Queue == nil || listed[0].Queue.State != "expired" {
		t.Fatal("environment list disagreed with queue")
	}
	searched, _, err := SearchEnvironmentSMS(env, "synthetic", 0, 10)
	if err != nil || len(searched) != 1 || searched[0].Queue == nil || searched[0].Queue.State != "expired" {
		t.Fatal("SMS search disagreed with queue")
	}
	combined, err := SearchEnvironmentCapturesContext(ctx, env, "synthetic", "", 10)
	if err != nil || len(combined.SMS) != 1 || combined.SMS[0].Queue == nil || combined.SMS[0].Queue.State != "expired" {
		t.Fatal("combined search disagreed with queue")
	}
	provider, err := ListTwilioSMSPage(ctx, env, "ACsynthetic", "", "", "", "", nil, 10)
	if err != nil || len(provider.Messages) != 1 || provider.Messages[0].Queue == nil || provider.Messages[0].Queue.State != "expired" {
		t.Fatal("provider list disagreed with queue")
	}
	timeline, _, err := ListCorrelationTimeline(ctx, env, "queue-flow", 0, 10)
	if err != nil || len(timeline) != 1 || timeline[0].Queue == nil || timeline[0].Queue.State != "expired" {
		t.Fatal("correlation timeline disagreed with queue")
	}
}
