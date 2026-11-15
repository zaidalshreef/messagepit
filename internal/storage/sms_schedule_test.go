package storage

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestScheduledCallbackServiceIdentityAndLegacyEvents(t *testing.T) {
	id := "SM0123456789abcdef0123456789abcdef"
	message := SMSMessage{From: "a", To: "b", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	callback := ScheduledSMSCallback{
		Job:      SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}},
		Canceled: syntheticSMSCallbackEvent(id, "canceled"),
	}
	valid := func() bool { return validScheduledSMSCallback(callback, LegacyEnvironmentID, "", id, message) }
	if !valid() {
		t.Fatal("legacy queued callbacks without a service field were rejected")
	}
	addService := func(event *SMSCallbackEvent, service string) {
		t.Helper()
		values, err := url.ParseQuery(event.Body)
		if err != nil {
			t.Fatal(err)
		}
		values.Set("MessagingServiceSid", service)
		event.Body = values.Encode()
	}
	addService(&callback.Job.Events[0], message.MessagingServiceSID)
	addService(&callback.Canceled, message.MessagingServiceSID)
	if !valid() {
		t.Fatal("matching service fields were rejected")
	}
	addService(&callback.Canceled, "MGother")
	if valid() {
		t.Fatal("mismatched service field was accepted")
	}
	addService(&callback.Canceled, "")
	if valid() {
		t.Fatal("empty service field was accepted")
	}
}

func TestScheduledSMSStorageCancellationAndRestart(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled.db"))
			config.LocalAuth, config.OpenWorkspace = mode == "local", mode == "open"
			setup("schedule_" + mode)
			defer Close()
			ctx := context.Background()
			environment := ""
			var token *ServiceToken
			if mode != "standalone" {
				environment = LegacyEnvironmentID
			}
			if mode == "local" {
				writer, _, err := IssueServiceToken(ctx, environment, "scheduled writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				token = &writer
			}
			var events <-chan scopedevents.Capture
			if environment != "" {
				var unsubscribe func()
				var err error
				events, unsubscribe, err = scopedevents.SubscribeCaptures(environment)
				if err != nil {
					t.Fatal(err)
				}
				defer unsubscribe()
			}
			id, err := NewTwilioSMSID(false)
			if err != nil {
				t.Fatal(err)
			}
			message := SMSMessage{From: "a", To: "b", Body: "Synthetic code 123456", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
			due := time.Now().Add(30 * time.Minute).Truncate(time.Millisecond)
			forced := message
			forced.ForcedMMS = true
			if _, err := StoreScheduledTwilioSMS(ctx, environment, token, "", forced, id, due, nil); !errors.Is(err, ErrInvalidScheduledSMS) {
				t.Fatal("forced MMS accepted an SMS identifier")
			}
			stored, err := StoreScheduledTwilioSMS(ctx, environment, token, "", message, id, due, nil)
			if err != nil || stored != id {
				t.Fatalf("unable to save scheduled SMS: %v", err)
			}
			if events != nil {
				select {
				case <-events:
					t.Fatal("scheduled capture notified before its due time")
				default:
				}
			}
			storedMessage, err := GetSMS(id)
			if err != nil || storedMessage.ScheduledAt != due.UnixMilli() || storedMessage.CanceledAt != 0 || storedMessage.Body != message.Body {
				t.Fatal("scheduled state was not stored with the SMS")
			}
			Close()
			if err := InitDB(); err != nil {
				t.Fatal(err)
			}
			storedMessage, err = GetSMS(id)
			if err != nil || storedMessage.ScheduledAt != due.UnixMilli() {
				t.Fatal("scheduled state was lost on restart")
			}
			actor := ServiceToken{EnvironmentID: environment}
			if environment != "" {
				if err := CancelScheduledTwilioSMS(ctx, ServiceToken{}, "account", id); !errors.Is(err, ErrRecordNotFound) {
					t.Fatal("a standalone identity canceled scoped work")
				}
			}
			if token != nil {
				actor = *token
				viewer, _, err := IssueServiceToken(ctx, environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if err := CancelScheduledTwilioSMS(ctx, viewer, "account", id); !errors.Is(err, ErrRecordNotFound) {
					t.Fatalf("viewer cancellation returned %v", err)
				}
			}
			if err := CancelScheduledTwilioSMS(ctx, actor, "other-account", id); !errors.Is(err, ErrRecordNotFound) {
				t.Fatalf("other account cancellation returned %v", err)
			}
			if err := CancelScheduledTwilioSMS(ctx, actor, "account", id); err != nil {
				t.Fatalf("authorized cancellation failed: %v", err)
			}
			storedMessage, err = GetSMS(id)
			if err != nil || storedMessage.CanceledAt <= 0 || storedMessage.CanceledAt >= storedMessage.ScheduledAt {
				t.Fatal("cancellation state was not saved")
			}
			if err := CancelScheduledTwilioSMS(ctx, actor, "account", id); !errors.Is(err, ErrScheduledSMSNotPending) {
				t.Fatalf("repeated cancellation returned %v", err)
			}
			if events != nil {
				select {
				case <-events:
					t.Fatal("cancellation published a capture event")
				default:
				}
			}
		})
	}
}

func TestScheduledSMSCallbackPersistenceAndAuthorization(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = true, false
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-callback.db"))
	setup("scheduled_callback")
	defer Close()
	ctx := context.Background()
	token, secret, err := IssueServiceToken(ctx, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	queued, canceled := syntheticSMSCallbackEvent(id, "queued"), syntheticSMSCallbackEvent(id, "canceled")
	queued.Signature = base64.StdEncoding.EncodeToString(make([]byte, 20))
	canceled.Signature = queued.Signature
	callback := ScheduledSMSCallback{Job: SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, TokenID: token.ID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{queued}}, Canceled: canceled}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, id, time.Now().Add(30*time.Minute), &callback); err != nil {
		t.Fatal(err)
	}
	report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != CallbackPending || len(report.Attempts) != 0 {
		t.Fatal("scheduled callback report was not persisted")
	}
	var work string
	var jobs int
	if err := db.QueryRow(`SELECT ScheduledWork FROM `+tenant("sms_mailbox")+` WHERE ID = ?`, id).Scan(&work); err != nil || strings.Contains(work, secret) || !strings.Contains(work, "canceled") {
		t.Fatal("scheduled callback did not retain the event without the credential")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("sms_callback_jobs")).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("future callback occupied an active callback slot")
	}
	unsignedID, _ := NewTwilioSMSID(false)
	unsigned := callback
	unsigned.Job.RecordID = unsignedID
	unsigned.Job.Events = []SMSCallbackEvent{syntheticSMSCallbackEvent(unsignedID, "queued")}
	unsigned.Canceled = syntheticSMSCallbackEvent(unsignedID, "canceled")
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, unsignedID, time.Now().Add(30*time.Minute), &unsigned); !errors.Is(err, ErrInvalidScheduledSMS) {
		t.Fatalf("unsigned scheduled callback returned %v", err)
	}
	if _, err := GetSMS(unsignedID); err == nil {
		t.Fatal("invalid callback left a scheduled capture")
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_scheduled_writer AFTER INSERT ON %s WHEN NEW.Body = 'revoke' BEGIN UPDATE %s SET Revoked = 1 WHERE ID = '%s'; END`, tenant("sms_mailbox"), tenant("service_tokens"), token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	revokedID, _ := NewTwilioSMSID(false)
	message.Body = "revoke"
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, revokedID, time.Now().Add(30*time.Minute), nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("in-flight revocation returned %v", err)
	}
	if _, err := GetSMS(revokedID); err == nil {
		t.Fatal("in-flight revocation left a scheduled capture")
	}
}

func TestScheduledSMSRejectsCredentialExpiryAtDue(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = true, false
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-expiry.db"))
	setup("scheduled_expiry")
	defer Close()
	ctx := context.Background()
	token, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, id, token.Expires, nil); !errors.Is(err, ErrScheduledSMSAfterExpiry) {
		t.Fatalf("schedule at credential expiry returned %v", err)
	}
	if _, err := GetSMS(id); err == nil {
		t.Fatal("expiry boundary left a scheduled capture")
	}
}

func TestScheduledSMSAtomicFailureAndCapacity(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = true, false
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-atomic.db"))
	setup("scheduled_atomic")
	defer Close()
	ctx := context.Background()
	token, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	events, unsubscribe, err := scopedevents.SubscribeCaptures(LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	trigger := fmt.Sprintf(`CREATE TRIGGER reject_scheduled_ownership BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic'); END`, tenant("message_ownership"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	due := time.Now().Add(30 * time.Minute)
	id, _ := NewTwilioSMSID(false)
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, id, due, nil); err == nil {
		t.Fatal("scheduled capture ignored an ownership failure")
	}
	if _, err := GetSMS(id); err == nil {
		t.Fatal("failed scheduled capture left a record")
	}
	select {
	case <-events:
		t.Fatal("failed scheduled capture published an event")
	default:
	}
	if _, err := db.Exec(`DROP TRIGGER reject_scheduled_ownership`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxScheduledSMS; i++ {
		id, _ := NewTwilioSMSID(false)
		if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, id, due, nil); err != nil {
			t.Fatalf("scheduled capture %d failed: %v", i, err)
		}
	}
	id, _ = NewTwilioSMSID(false)
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, &token, "", message, id, due, nil); !errors.Is(err, ErrScheduledSMSUnavailable) {
		t.Fatalf("full scheduled queue returned %v", err)
	}
	if _, err := GetSMS(id); err == nil {
		t.Fatal("capacity rejection left a capture")
	}
}

func TestScheduledSMSConcurrentCancellation(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-concurrent.db"))
	setup("scheduled_concurrent")
	defer Close()
	ctx := context.Background()
	id, _ := NewTwilioSMSID(false)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	if _, err := StoreScheduledTwilioSMS(ctx, "", nil, "", message, id, time.Now().Add(30*time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 20)
	var group sync.WaitGroup
	for range 20 {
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
		t.Fatalf("%d competing cancellations succeeded", success)
	}
}

func TestScheduledSMSCorrelationTimelineShowsState(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	config.LocalAuth, config.OpenWorkspace = false, true
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-timeline.db"))
	setup("scheduled_timeline")
	defer Close()
	ctx := context.Background()
	id, _ := NewTwilioSMSID(false)
	due := time.Now().Add(30 * time.Minute).Truncate(time.Millisecond)
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", AccountSID: "account", MessagingServiceSID: "MGsynthetic"}
	if _, err := StoreScheduledTwilioSMS(ctx, LegacyEnvironmentID, nil, "run-123", message, id, due, nil); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		items, total, err := ListCorrelationTimeline(ctx, LegacyEnvironmentID, "run-123", 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].Schedule == nil || items[0].Schedule.State != want || items[0].Schedule.Due.UnixMilli() != due.UnixMilli() {
			t.Fatalf("timeline did not expose %s and its due time: %v", want, err)
		}
	}
	check("scheduled")
	if err := CancelScheduledTwilioSMS(ctx, ServiceToken{EnvironmentID: LegacyEnvironmentID}, "account", id); err != nil {
		t.Fatal(err)
	}
	check("canceled")
}
