package storage

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestScheduledSMSReleaseAndCancellation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-release.db"))
			config.LocalAuth, config.OpenWorkspace = mode == "local", mode == "open"
			setup("release_" + mode)
			defer Close()
			ctx := context.Background()
			environment := ""
			var token *ServiceToken
			if mode != "standalone" {
				environment = LegacyEnvironmentID
			}
			if mode == "local" {
				writer, _, err := IssueServiceToken(ctx, environment, "writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				token = &writer
			}
			var events <-chan scopedevents.Capture
			if environment != "" {
				var stop func()
				var err error
				events, stop, err = scopedevents.SubscribeCaptures(environment)
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
			}
			message := SMSMessage{From: "a", To: "b", Body: "Synthetic code 123456", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
			id, _ := NewTwilioSMSID(false)
			if _, err := StoreScheduledTwilioSMS(ctx, environment, token, "", message, id, time.Now().Add(30*time.Minute), nil); err != nil {
				t.Fatal(err)
			}
			if claim, err := ClaimScheduledSMSWork(ctx, time.Now()); err != nil || claim != nil {
				t.Fatal("scheduled work was claimed before it was due")
			}
			past := time.Now().Add(-time.Second).UnixMilli()
			if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, id); err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			claims := make(chan *ClaimedScheduledSMSWork, 20)
			failures := make(chan error, 20)
			var group sync.WaitGroup
			for range 20 {
				group.Add(1)
				go func() {
					defer group.Done()
					<-start
					claim, err := ClaimScheduledSMSWork(ctx, time.Now())
					claims <- claim
					failures <- err
				}()
			}
			close(start)
			group.Wait()
			close(claims)
			close(failures)
			for err := range failures {
				if err != nil {
					t.Fatal(err)
				}
			}
			var claimed *ClaimedScheduledSMSWork
			for item := range claims {
				if item != nil {
					if claimed != nil {
						t.Fatal("multiple workers claimed the same release")
					}
					claimed = item
				}
			}
			if claimed == nil || !claimed.ReleasedNow || claimed.Canceled {
				t.Fatal("due work did not obtain a release lease")
			}
			if err := NotifyScheduledSMSRelease(ctx, claimed); err != nil {
				t.Fatal(err)
			}
			if events != nil {
				select {
				case event := <-events:
					if event.ID != id || event.Kind != "sms" {
						t.Fatal("wrong capture event after release")
					}
				default:
					t.Fatal("released capture was not announced")
				}
			}
			if err := FinishScheduledSMSWork(ctx, claimed, time.Now()); err != nil {
				t.Fatal(err)
			}
			got, err := GetSMS(id)
			if err != nil || got.ReleasedAt < past || got.CanceledAt != 0 || got.StoppedAt != 0 {
				t.Fatal("durable release state is invalid")
			}
			if err := NotifyScheduledSMSRelease(ctx, claimed); !errors.Is(err, ErrScheduledSMSLeaseLost) {
				t.Fatal("completed work reused its stale release lease")
			}
			canceledID, _ := NewTwilioSMSID(false)
			if _, err := StoreScheduledTwilioSMS(ctx, environment, token, "", message, canceledID, time.Now().Add(30*time.Minute), nil); err != nil {
				t.Fatal(err)
			}
			actor := ServiceToken{EnvironmentID: environment}
			if token != nil {
				actor = *token
			}
			if err := CancelScheduledTwilioSMS(ctx, actor, "account", canceledID); err != nil {
				t.Fatal(err)
			}
			canceled, err := ClaimScheduledSMSWork(ctx, time.Now().Add(time.Second))
			if err != nil || canceled == nil || !canceled.Canceled || canceled.ReleasedNow {
				t.Fatal("canceled work was not claimed without release")
			}
			if err := NotifyScheduledSMSRelease(ctx, canceled); err != nil {
				t.Fatal(err)
			}
			if err := FinishScheduledSMSWork(ctx, canceled, time.Now()); err != nil {
				t.Fatal(err)
			}
			if events != nil {
				select {
				case <-events:
					t.Fatal("canceled SMS emitted a capture event")
				default:
				}
			}
		})
	}
}

func TestScheduledSMSRevokedCredentialStopsRelease(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = true, false
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-revoked.db"))
	setup("release_revoked")
	defer Close()
	ctx := context.Background()
	token, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	events, stop, err := scopedevents.SubscribeCaptures(LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	queued, canceled := syntheticSMSCallbackEvent(id, "queued"), syntheticSMSCallbackEvent(id, "canceled")
	queued.Signature = base64.StdEncoding.EncodeToString(make([]byte, 20))
	canceled.Signature = queued.Signature
	callback := ScheduledSMSCallback{Job: SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, TokenID: token.ID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{queued}}, Canceled: canceled}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, id, time.Now().Add(30*time.Minute), &callback); err != nil {
		t.Fatal(err)
	}
	if err := RevokeServiceToken(ctx, LegacyEnvironmentID, token.ID); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, id); err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimScheduledSMSWork(ctx, time.Now())
	if err != nil || claim != nil {
		t.Fatalf("revoked work unexpectedly released: %v", err)
	}
	got, err := GetSMS(id)
	if err != nil || got.StoppedAt < past || got.ReleasedAt != 0 {
		t.Fatal("revoked scheduled work did not persist its stopped state")
	}
	report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != CallbackStopped || len(report.Attempts) != 1 || report.Attempts[0].Outcome != CallbackBlocked {
		t.Fatal("revoked callback report did not stop")
	}
	var jobs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("sms_callback_jobs")).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("revoked scheduled work created an active callback")
	}
	select {
	case <-events:
		t.Fatal("revoked scheduled work published a capture")
	default:
	}
}

func TestScheduledSMSRetentionRemovesPendingWork(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = false, true
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-retention.db"))
	setup("scheduled_retention")
	defer Close()
	ctx := context.Background()
	if err := SetEnvironmentRetention(ctx, LegacyEnvironmentID, 3600); err != nil {
		t.Fatal(err)
	}
	events, stop, err := scopedevents.SubscribeCaptures(LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	callback := ScheduledSMSCallback{Job: SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}, Canceled: syntheticSMSCallbackEvent(id, "canceled")}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, nil, "", message, id, time.Now().Add(30*time.Minute), &callback); err != nil {
		t.Fatal(err)
	}
	if err := PruneEnvironmentRecords(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if claim, err := ClaimScheduledSMSWork(ctx, time.Now().Add(2*time.Hour)); err != nil || claim != nil {
		t.Fatal("retention left scheduled work eligible for release")
	}
	if report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id); err != nil || report != nil {
		t.Fatal("retention left a scheduled callback report")
	}
	var jobs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("sms_callback_jobs")).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("retention left a callback job")
	}
	select {
	case <-events:
		t.Fatal("retention emitted a capture event")
	default:
	}
}

func TestScheduledSMSCorruptWorkCannotBeCanceled(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = false, true
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-corrupt.db"))
	setup("scheduled_corrupt")
	defer Close()
	ctx := context.Background()
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, nil, "", message, id, time.Now().Add(30*time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET ScheduledWork = ? WHERE ID = ?`, `{"environment_id":"invalid"}`, id); err != nil {
		t.Fatal(err)
	}
	if err := CancelScheduledTwilioSMS(ctx, ServiceToken{EnvironmentID: LegacyEnvironmentID}, "account", id); !errors.Is(err, ErrInvalidScheduledSMS) {
		t.Fatalf("corrupt work cancellation returned %v", err)
	}
	var canceled int64
	if err := db.QueryRow(`SELECT CanceledAt FROM `+tenant("sms_mailbox")+` WHERE ID = ?`, id).Scan(&canceled); err != nil || canceled != 0 {
		t.Fatal("corrupt work was modified")
	}
}

func TestScheduledSMSCallbackQueueCapacityAndRecovery(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = false, true
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-callback-capacity.db"))
	setup("scheduled_callback_capacity")
	defer Close()
	ctx := context.Background()
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	var occupied []string
	for range MaxSMSCallbackJobs {
		id, _ := NewTwilioSMSID(false)
		job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
		if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); err != nil {
			t.Fatal(err)
		}
		occupied = append(occupied, id)
	}
	id, _ := NewTwilioSMSID(false)
	callback := ScheduledSMSCallback{Job: SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}, Canceled: syntheticSMSCallbackEvent(id, "canceled")}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, nil, "", message, id, time.Now().Add(30*time.Minute), &callback); err != nil {
		t.Fatal(err)
	}
	if err := CancelScheduledTwilioSMS(ctx, ServiceToken{EnvironmentID: LegacyEnvironmentID}, "account", id); err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimScheduledSMSWork(ctx, time.Now().Add(time.Second))
	if err != nil || claim == nil || !claim.Canceled {
		t.Fatal("canceled callback was not claimed")
	}
	if err := TransferScheduledSMSCallback(ctx, claim); !errors.Is(err, ErrSMSCallbackQueueFull) {
		t.Fatalf("full callback queue returned %v", err)
	}
	var work string
	if err := db.QueryRow(`SELECT ScheduledWork FROM `+tenant("sms_mailbox")+` WHERE ID = ?`, id).Scan(&work); err != nil || work == "" {
		t.Fatal("failed transfer lost pending scheduled callback work")
	}
	if err := DeleteTwilioSMS(ctx, ServiceToken{EnvironmentID: LegacyEnvironmentID}, "account", occupied[0]); err != nil {
		t.Fatal(err)
	}
	if err := TransferScheduledSMSCallback(ctx, claim); err != nil {
		t.Fatalf("callback transfer did not recover: %v", err)
	}
	if err := db.QueryRow(`SELECT ScheduledWork FROM `+tenant("sms_mailbox")+` WHERE ID = ?`, id).Scan(&work); err != nil || work != "" {
		t.Fatal("completed transfer retained private work")
	}
	job, err := ClaimSMSCallbackJob(ctx, id, time.Now().Add(time.Second))
	if err != nil || job == nil || len(job.Events) != 1 || job.Events[0].Status != "canceled" {
		t.Fatal("scheduled cancellation did not enqueue its canceled event")
	}
}

func TestScheduledSMSExpiredLeaseRecoversWithoutRepeatCapture(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = false, true
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-lease.db"))
	setup("scheduled_lease")
	defer Close()
	ctx := context.Background()
	events, stop, err := scopedevents.SubscribeCaptures(LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, nil, "", message, id, time.Now().Add(30*time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, id); err != nil {
		t.Fatal(err)
	}
	first, err := ClaimScheduledSMSWork(ctx, time.Now())
	if err != nil || first == nil || !first.ReleasedNow {
		t.Fatal("first worker did not claim release")
	}
	if err := NotifyScheduledSMSRelease(ctx, first); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	default:
		t.Fatal("first release was not announced")
	}
	if _, err := db.Exec(`UPDATE `+tenant("sms_mailbox")+` SET ScheduledWork = json_set(ScheduledWork, '$.lease_until', ?), ScheduledWorkNext = ? WHERE ID = ?`, past, past, id); err != nil {
		t.Fatal(err)
	}
	recovered, err := ClaimScheduledSMSWork(ctx, time.Now())
	if err != nil || recovered == nil || recovered.ReleasedNow {
		t.Fatalf("expired lease was not recovered: %v", err)
	}
	if err := FinishScheduledSMSWork(ctx, first, time.Now()); !errors.Is(err, ErrScheduledSMSLeaseLost) {
		t.Fatal("stale worker advanced the recovered release")
	}
	if err := NotifyScheduledSMSRelease(ctx, recovered); err != nil {
		t.Fatal(err)
	}
	if err := FinishScheduledSMSWork(ctx, recovered, time.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
		t.Fatal("recovered release repeated the capture event")
	default:
	}
}
