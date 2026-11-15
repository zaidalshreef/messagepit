package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
)

func syntheticSMSCallbackEvent(id, status string) SMSCallbackEvent {
	values := url.Values{"MessageSid": {id}, "SmsSid": {id}, "MessageStatus": {status}, "SmsStatus": {status}, "From": {"a"}, "To": {"b"}, "AccountSid": {"account"}, "ApiVersion": {"2010-04-01"}}
	return SMSCallbackEvent{Status: status, Body: values.Encode()}
}

func TestSMSCallbackServiceMustMatchCapture(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-service.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", MessagingServiceSID: "MGsynthetic"}
	event := syntheticSMSCallbackEvent(id, "queued")
	params, err := url.ParseQuery(event.Body)
	if err != nil {
		t.Fatal(err)
	}
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{event}}
	params.Set("MessagingServiceSid", "MGother")
	job.Events[0].Body = params.Encode()
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("mismatched service returned %v", err)
	}
	if _, err := GetSMS(id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("mismatched callback left a capture")
	}
	params.Set("MessagingServiceSid", message.MessagingServiceSID)
	job.Events[0].Body = params.Encode()
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); err != nil {
		t.Fatalf("matching service did not recover: %v", err)
	}
}

func TestSMSCallbackMMSModeMustMatchCapture(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-mms.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := NewTwilioSMSID(true)
	if err != nil {
		t.Fatal(err)
	}
	message := SMSMessage{From: "a", To: "b", Body: "synthetic", ForcedMMS: true}
	event := syntheticSMSCallbackEvent(id, "delivered")
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{event}}
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("missing MMS mode returned %v", err)
	}
	if _, err := GetSMS(id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("mismatched callback left a capture")
	}
	params, err := url.ParseQuery(event.Body)
	if err != nil {
		t.Fatal(err)
	}
	params.Set("SentAs", "MMS")
	job.Events[0].Body = params.Encode()
	message.ForcedMMS = false
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("unexpected MMS mode returned %v", err)
	}
	message.ForcedMMS = true
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); err != nil {
		t.Fatalf("matching MMS mode did not recover: %v", err)
	}
}

func TestSMSCallbackQueueRejectsUnsignedLocalEvents(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-unsigned.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	token, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "sender", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, TokenID: token.ID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, &token, "", SMSMessage{From: "a", To: "b", Body: "synthetic"}, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("unsigned local-account callback returned %v", err)
	}
	stats, err := GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("unsigned callback left a captured message")
	}
}

func TestSMSCallbackQueueConcurrentClaims(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-claims.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", SMSMessage{From: "a", To: "b", Body: "synthetic"}, job); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan *ClaimedSMSCallbackJob, 20)
	errorsSeen := make(chan error, 20)
	var group sync.WaitGroup
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			claimed, err := ClaimSMSCallbackJob(ctx, id, time.Now().Add(time.Second))
			results <- claimed
			errorsSeen <- err
		}()
	}
	close(start)
	group.Wait()
	close(results)
	close(errorsSeen)
	for err := range errorsSeen {
		if err != nil {
			t.Fatal(err)
		}
	}
	claimed := 0
	for result := range results {
		if result != nil {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("%d workers claimed the same callback", claimed)
	}
}

func TestSMSCallbackQueueCorruptJobDoesNotBlockOtherJobs(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-corrupt.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	var ids []string
	for range 2 {
		id, err := NewTwilioSMSID(false)
		if err != nil {
			t.Fatal(err)
		}
		job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
		if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", SMSMessage{From: "a", To: "b", Body: "synthetic"}, job); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if _, err := db.Exec(`UPDATE sms_callback_jobs SET Events = '[{"status":"queued","body":"Body=private","signature":""}]', NextAt = 0 WHERE RecordID = ?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second)
	if _, err := ClaimSMSCallbackJob(ctx, "", now); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("corrupt callback returned %v", err)
	}
	claimed, err := ClaimSMSCallbackJob(ctx, "", now)
	if err != nil || claimed == nil || claimed.RecordID != ids[1] {
		t.Fatalf("corrupt callback blocked unrelated work: %v", err)
	}
}

func TestSMSCallbackQueueEnvironmentDeletionIsScoped(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-environment.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Callback deletion")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("default environment: %v", err)
	}
	var ids []string
	for _, environment := range []string{environments[0].ID, LegacyEnvironmentID} {
		id, err := NewTwilioSMSID(false)
		if err != nil {
			t.Fatal(err)
		}
		job := SMSCallbackJob{RecordID: id, EnvironmentID: environment, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
		if _, err := StoreTwilioSMSWithCallback(ctx, environment, nil, "", SMSMessage{From: "a", To: "b", Body: "synthetic"}, job); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, environments[0].ID); err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs WHERE RecordID = ?`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != i {
			t.Fatalf("environment deletion left %d jobs for record %d", count, i)
		}
	}
}

func TestSMSCallbackQueueRejectsUnexpectedEventContent(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-invalid.db"))
	setup("")
	defer Close()
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	event := syntheticSMSCallbackEvent(id, "queued")
	event.Body += "&Body=private-message"
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{event}}
	if _, err := StoreTwilioSMSWithCallback(context.Background(), LegacyEnvironmentID, nil, "", SMSMessage{From: "a", To: "b", Body: "synthetic"}, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("unexpected event field was accepted: %v", err)
	}
	stats, err := GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("invalid callback left a captured message")
	}
}

func TestSMSCallbackQueueCaptureIsAtomic(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-atomic.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
	message := SMSMessage{From: "sender", To: "recipient", Body: "synthetic", AccountSID: "account"}
	if _, err := db.Exec(`CREATE TRIGGER reject_test_callback_job BEFORE INSERT ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); err == nil {
		t.Fatal("capture succeeded despite callback queue failure")
	}
	for _, table := range []string{"sms_mailbox", "sms_callback_reports", "sms_callback_jobs", "message_ownership"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed capture left rows in %s: %d, %v", table, count, err)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER reject_test_callback_job`); err != nil {
		t.Fatal(err)
	}
	if result, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); err != nil || result != id {
		t.Fatalf("capture did not recover: %v", err)
	}
	report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != CallbackPending {
		t.Fatalf("callback report missing: %v", err)
	}
	if err := DeleteEnvironmentRecord(ctx, "sms", id, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatal("deleting the capture left its queued callback")
	}
	job.TokenID = "not-the-credential"
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("callback accepted a mismatched credential: %v", err)
	}
}

func TestSMSCallbackQueueLeaseAndProgressRecovery(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-lease.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Delay: time.Second, Events: []SMSCallbackEvent{
		syntheticSMSCallbackEvent(id, "queued"), syntheticSMSCallbackEvent(id, "sent"), syntheticSMSCallbackEvent(id, "delivered"),
	}}
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", SMSMessage{From: "a", To: "b", Body: "synthetic"}, job); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second)
	first, err := ClaimSMSCallbackJob(ctx, id, now)
	if err != nil || first == nil {
		t.Fatalf("first worker could not claim job: %v", err)
	}
	if second, err := ClaimSMSCallbackJob(ctx, id, now); err != nil || second != nil {
		t.Fatal("another worker claimed an active lease")
	}
	resumed, err := ClaimSMSCallbackJob(ctx, id, now.Add(smsCallbackLeaseDuration+time.Second))
	if err != nil || resumed == nil || resumed.LeaseToken == first.LeaseToken {
		t.Fatal("expired lease was not recovered")
	}
	accepted := SMSCallbackAttempt{Status: "queued", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}
	if _, err := RecordSMSCallbackAttempt(ctx, first, accepted, false, now); !errors.Is(err, ErrSMSCallbackLeaseLost) {
		t.Fatalf("stale worker advanced the job: %v", err)
	}
	if err := ReleaseSMSCallbackLease(ctx, first, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_test_callback_progress BEFORE UPDATE OF Step ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordSMSCallbackAttempt(ctx, resumed, accepted, false, now); err == nil {
		t.Fatal("progress succeeded during an injected queue failure")
	}
	report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != CallbackPending || len(report.Attempts) != 0 {
		t.Fatal("queue failure left a partial callback report")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_test_callback_progress`); err != nil {
		t.Fatal(err)
	}
	if finished, err := RecordSMSCallbackAttempt(ctx, resumed, accepted, false, now); err != nil || finished || resumed.Step != 1 || !resumed.NextAt.Equal(now.Add(time.Second)) {
		t.Fatalf("callback progress did not recover: %v", err)
	}
	report, err = ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != CallbackRunning || len(report.Attempts) != 1 {
		t.Fatal("recovered callback progress was not recorded")
	}
}

func TestSMSCallbackQueueCapacityRollsBackCapture(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "callback-capacity.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	message := SMSMessage{From: "a", To: "b", Body: "synthetic"}
	var ids []string
	for i := 0; i <= MaxSMSCallbackJobs; i++ {
		id, err := NewTwilioSMSID(false)
		if err != nil {
			t.Fatal(err)
		}
		job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
		_, err = StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job)
		if i == MaxSMSCallbackJobs {
			if !errors.Is(err, ErrSMSCallbackQueueFull) {
				t.Fatalf("full queue returned %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for _, table := range []string{"sms_mailbox", "sms_callback_reports", "sms_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != MaxSMSCallbackJobs {
			t.Fatalf("queue capacity left %d rows in %s: %v", count, table, err)
		}
	}
	if err := DeleteEnvironmentRecord(ctx, "sms", ids[0], LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	id, _ := NewTwilioSMSID(false)
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{syntheticSMSCallbackEvent(id, "queued")}}
	if _, err := StoreTwilioSMSWithCallback(ctx, LegacyEnvironmentID, nil, "", message, job); err != nil {
		t.Fatalf("queue did not accept work after cleanup: %v", err)
	}
}

func TestSMSCallbackQueueMigrationRollsBackAndRetries(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "callback-migration.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		_ = db.Close()
		db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant
	}()
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	var exists int
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='sms_callback_jobs')`).Scan(&exists); err != nil || exists != 1 {
		t.Fatalf("callback queue migration missing: exists=%d error=%v", exists, err)
	}
	for _, query := range []string{
		`CREATE TABLE synthetic_callback_sentinel (Value TEXT NOT NULL)`,
		`INSERT INTO synthetic_callback_sentinel (Value) VALUES ('preserve')`,
		`DROP TRIGGER delete_sms_callback_job`,
		`DROP TRIGGER delete_environment_sms_callback_jobs`,
		`DROP TABLE sms_callback_jobs`,
		`DELETE FROM schemas WHERE Version = '4.22.0'`,
		`CREATE TRIGGER reject_callback_queue_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.22.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("callback queue migration accepted marker failure")
	}
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='sms_callback_jobs')`).Scan(&exists); err != nil || exists != 0 {
		t.Fatal("failed migration left a partial callback queue")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_callback_queue_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("callback queue migration did not recover: %v", err)
	}
	var value string
	if err := db.QueryRow(`SELECT Value FROM synthetic_callback_sentinel`).Scan(&value); err != nil || value != "preserve" {
		t.Fatal("migration changed existing data")
	}
}
