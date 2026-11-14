package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

func emailCallbackWorkspace(t *testing.T) {
	t.Helper()
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-callback.db"))
	oldOpen, oldLocal, oldPolicy := config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile = oldOpen, oldLocal, oldPolicy
	})
	config.OpenWorkspace, config.LocalAuth = true, false
	path := filepath.Join(t.TempDir(), "email-policy.json")
	policy := `{"targets":[{"environment_id":"` + LegacyEnvironmentID + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
	if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
	setup("")
	t.Cleanup(Close)
}

func TestEmailCallbackLeaseAndProgressAreRecoverable(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	body := []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second)
	first, err := ClaimEmailCallbackJob(ctx, now)
	if err != nil || first == nil || first.Step != 0 {
		t.Fatalf("first worker could not claim event: %v", err)
	}
	if another, err := ClaimEmailCallbackJob(ctx, now); err != nil || another != nil {
		t.Fatal("two workers claimed the same event")
	}
	second, err := ClaimEmailCallbackJob(ctx, now.Add(31*time.Second))
	if err != nil || second == nil || second.ID != first.ID {
		t.Fatalf("expired callback lease was not recovered: %v", err)
	}
	attempt := EmailCallbackAttempt{Event: "processed", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}
	if _, err := RecordEmailCallbackAttempt(ctx, first, attempt, false, now); !errors.Is(err, ErrEmailCallbackLeaseLost) {
		t.Fatalf("stale worker changed callback progress: %v", err)
	}
	if err := MarkEmailCallbackRunning(ctx, second); err != nil {
		t.Fatal(err)
	}
	finished, err := RecordEmailCallbackAttempt(ctx, second, attempt, false, now.Add(31*time.Second))
	if err != nil || finished || second.Step != 1 {
		t.Fatalf("accepted event did not advance: %v", err)
	}
	attempt = EmailCallbackAttempt{Event: "delivered", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}
	finished, err = RecordEmailCallbackAttempt(ctx, second, attempt, false, now.Add(32*time.Second))
	if err != nil || !finished {
		t.Fatalf("callback sequence did not finish: %v", err)
	}
	var jobs int
	var state string
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("finished callback remains queued")
	}
	if err := db.QueryRow(`SELECT State FROM email_callback_reports WHERE ID = ?`, second.ID).Scan(&state); err != nil || state != string(CallbackCompleted) {
		t.Fatal("callback activity did not retain completion")
	}
}

func TestEmailCallbackOnlyOneConcurrentWorkerClaimsAJob(t *testing.T) {
	emailCallbackWorkspace(t)
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan *EmailCallbackJob, 20)
	errorsSeen := make(chan error, 20)
	var group sync.WaitGroup
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			job, err := ClaimEmailCallbackJob(context.Background(), time.Now().Add(time.Second))
			results <- job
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
	for job := range results {
		if job != nil {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("%d workers claimed one callback", claimed)
	}
}

func TestEmailCallbackReportWriteFailureDoesNotAdvanceJob(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Second)
	job, err := ClaimEmailCallbackJob(ctx, now)
	if err != nil || job == nil {
		t.Fatalf("claim callback: %v", err)
	}
	if err := MarkEmailCallbackRunning(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER skip_callback_report BEFORE UPDATE OF Attempts ON email_callback_reports BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	attempt := EmailCallbackAttempt{Event: "processed", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}
	if _, err := RecordEmailCallbackAttempt(ctx, job, attempt, false, now); err == nil {
		t.Fatal("callback advanced when its activity report was not recorded")
	}
	var step int
	var attempts string
	if err := db.QueryRow(`SELECT Step FROM email_callback_jobs WHERE ID = ?`, job.ID).Scan(&step); err != nil || step != 0 {
		t.Fatalf("callback progress changed after failed report write: step %d, error %v", step, err)
	}
	if err := db.QueryRow(`SELECT Attempts FROM email_callback_reports WHERE ID = ?`, job.ID).Scan(&attempts); err != nil || attempts != `[]` {
		t.Fatalf("callback report changed after failed write: %q, error %v", attempts, err)
	}
	if _, err := db.Exec(`DROP TRIGGER skip_callback_report`); err != nil {
		t.Fatal(err)
	}
	if finished, err := RecordEmailCallbackAttempt(ctx, job, attempt, false, now); err != nil || finished || job.Step != 1 {
		t.Fatalf("callback could not recover after report write failure: %v", err)
	}
}

func TestEmailCallbackCaptureQueuesPrivateRecipientEventsAtomically(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: first@example.test\r\nCc: copy@example.test\r\nBcc: private@example.test\r\nSubject: Synthetic\r\nMessage-ID: <one@example.test>\r\n\r\nPrivate synthetic body")}
	id, err := StoreEmailCaptureInEnvironment(ctx, LegacyEnvironmentID, capture, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT Recipient, Events FROM email_callback_jobs WHERE RecordID = ? AND EnvironmentID = ? ORDER BY Recipient`, id, LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var recipient, encoded string
		if err := rows.Scan(&recipient, &encoded); err != nil {
			t.Fatal(err)
		}
		var events []struct {
			Name string          `json:"name"`
			Body json.RawMessage `json:"body"`
		}
		if err := json.Unmarshal([]byte(encoded), &events); err != nil || len(events) != 2 {
			t.Fatal("queued email events are missing")
		}
		for _, event := range events {
			var body []map[string]any
			if err := json.Unmarshal(event.Body, &body); err != nil || len(body) != 1 || body[0]["email"] != recipient {
				t.Fatal("event was not addressed to its own recipient")
			}
			if strings.Contains(string(event.Body), "Private synthetic body") {
				t.Fatal("event included the message body")
			}
			for _, other := range []string{"first@example.test", "copy@example.test", "private@example.test"} {
				if other != recipient && strings.Contains(string(event.Body), other) {
					t.Fatal("event disclosed another recipient")
				}
			}
		}
		seen[recipient] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || !seen["first@example.test"] || !seen["copy@example.test"] || !seen["private@example.test"] {
		t.Fatal("capture did not queue all three recipients")
	}
}

func TestEmailCallbackFailureRollsBackCapture(t *testing.T) {
	emailCallbackWorkspace(t)
	if _, err := db.Exec(`CREATE TRIGGER reject_email_callback BEFORE INSERT ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); err == nil {
		t.Fatal("capture succeeded when its callback job could not be stored")
	}
	messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10)
	if err != nil || len(messages) != 0 {
		t.Fatal("failed callback insertion left a partial capture")
	}
}

func TestScheduledEmailCallbackIsQueuedWithReleasedCapture(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	capture := EmailCapture{
		Body:               []byte("From: sender@example.test\r\nTo: header-only@example.test\r\nSubject: Synthetic\r\n\r\nBody"),
		CallbackRecipients: []string{"envelope@example.test"},
	}
	if _, err := QueueEmailCaptures(ctx, LegacyEnvironmentID, "", []EmailCapture{capture}, nil, due); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatal("callback was queued before the scheduled capture")
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_scheduled_email_callback BEFORE INSERT ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err == nil {
		t.Fatal("scheduled callback failure was not reported")
	}
	if messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("failed scheduled callback left a captured message")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_scheduled_email_callback`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var recipient string
	if err := db.QueryRow(`SELECT Recipient FROM email_callback_jobs`).Scan(&recipient); err != nil || recipient != "envelope@example.test" {
		t.Fatal("scheduled release lost its original envelope recipient")
	}
}

func queueEmailCallbackTestCapture(t *testing.T, mode string, capture EmailCapture, due time.Time) {
	t.Helper()
	ctx := context.Background()
	timed := []TimedEmailCapture{{Capture: capture, Due: due}}
	var err error
	switch mode {
	case "batch":
		_, err = QueueEmailCaptures(ctx, LegacyEnvironmentID, "", []EmailCapture{capture}, nil, due)
	case "timed":
		err = StoreTimedEmailCaptures(ctx, LegacyEnvironmentID, "", timed, nil)
	case "smtp-timed":
		_, err = StoreSMTPTimedCaptures(ctx, LegacyEnvironmentID, "", timed, nil, false)
	default:
		t.Fatal("unknown queue mode")
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestLegacyScheduledEmailDoesNotInventCallbackRecipients(t *testing.T) {
	for _, mode := range []string{"batch", "timed", "smtp-timed"} {
		t.Run(mode, func(t *testing.T) {
			emailCallbackWorkspace(t)
			ctx := context.Background()
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: header-only@example.test\r\nSubject: Synthetic\r\n\r\nBody")}
			queueEmailCallbackTestCapture(t, mode, capture, due)
			var payload string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails`).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			var decoded scheduledPayload
			if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.SMTPTimed != nil {
				decoded.SMTPTimed.Items[0].Capture.CallbackRecipients = nil
			} else {
				decoded.Captures[0].CallbackRecipients = nil
			}
			encoded, err := json.Marshal(decoded)
			if err != nil || !strings.Contains(string(encoded), `,"CallbackRecipients":null`) {
				t.Fatal("could not construct a legacy scheduled payload")
			}
			legacy := strings.ReplaceAll(string(encoded), `,"CallbackRecipients":null`, "")
			legacy = strings.ReplaceAll(legacy, `,"CallbackRecipientSelectionKnown":true`, "")
			if _, err := db.Exec(`UPDATE scheduled_emails SET Payload = ?`, legacy); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(ctx, due); err != nil {
				t.Fatal(err)
			}
			messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10)
			if err != nil || len(messages) != 1 {
				t.Fatal("legacy scheduled message was not captured")
			}
			var jobs int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
				t.Fatal("legacy scheduled message invented a callback recipient from its headers")
			}
		})
	}
}

func TestNewScheduledEmailKeepsCallbackRecipientsWhenPolicyIsEnabledLater(t *testing.T) {
	for _, mode := range []string{"batch", "timed", "smtp-timed"} {
		t.Run(mode, func(t *testing.T) {
			emailCallbackWorkspace(t)
			ctx := context.Background()
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			policy := config.ScopedEmailCallbackPolicyFile
			config.ScopedEmailCallbackPolicyFile = ""
			capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")}
			queueEmailCallbackTestCapture(t, mode, capture, due)
			config.ScopedEmailCallbackPolicyFile = policy
			if err := processScheduledEmails(ctx, due); err != nil {
				t.Fatal(err)
			}
			var recipient string
			if err := db.QueryRow(`SELECT Recipient FROM email_callback_jobs`).Scan(&recipient); err != nil || recipient != "receiver@example.test" {
				t.Fatalf("new scheduled message lost its callback recipient: %v", err)
			}
		})
	}
}

func TestManagedEmailEventsUseRecipientsAfterPolicyIsEnabled(t *testing.T) {
	for _, mode := range []string{"batch", "timed", "smtp-timed"} {
		t.Run(mode, func(t *testing.T) {
			emailCallbackWorkspace(t)
			config.ScopedEmailCallbackPolicyFile = ""
			ctx := context.Background()
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			capture := EmailCapture{
				Body:               []byte("From: sender@example.test\r\nTo: header-only@example.test\r\nSubject: Synthetic\r\n\r\nBody"),
				CallbackRecipients: []string{"envelope@example.test"},
			}
			queueEmailCallbackTestCapture(t, mode, capture, due)
			policy := `{"targets":[{"environment_id":"` + LegacyEnvironmentID + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
			admin := websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}
			if ok, err := CompareAndSwapManagedReceiverPolicy(ctx, admin, EmailEventPolicy, LegacyEnvironmentID, "", false, policy); err != nil || !ok {
				t.Fatalf("managed policy save: %v", err)
			}
			if err := processScheduledEmails(ctx, due); err != nil {
				t.Fatal(err)
			}
			var recipient string
			if err := db.QueryRow(`SELECT Recipient FROM email_callback_jobs`).Scan(&recipient); err != nil || recipient != "envelope@example.test" {
				t.Fatalf("scheduled callback did not preserve its envelope recipient: %v", err)
			}
		})
	}
}

func TestManagedEmailEventsPreserveScenarioAndMetadata(t *testing.T) {
	emailCallbackWorkspace(t)
	config.ScopedEmailCallbackPolicyFile = ""
	ctx := context.Background()
	policy := `{"targets":[{"environment_id":"` + LegacyEnvironmentID + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
	admin := websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}
	if ok, err := CompareAndSwapManagedReceiverPolicy(ctx, admin, EmailEventPolicy, LegacyEnvironmentID, "", false, policy); err != nil || !ok {
		t.Fatalf("managed policy save: %v", err)
	}
	for _, tc := range []struct{ header, notification string }{
		{`{"category":"release","unique_args":{"run":"smoke","notification_id":"explicit"}}`, "explicit"},
		{`{"category":"release","unique_args":{"run":"smoke"}}`, "fallback"},
	} {
		body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\nX-SMTPAPI: " + tc.header + "\r\nX-Notification-Id: fallback\r\nX-MessagePit-Scenario: bounce\r\n\r\nBody")
		id, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &body, nil)
		if err != nil {
			t.Fatal(err)
		}
		var encoded string
		if err := db.QueryRow(`SELECT Events FROM email_callback_jobs WHERE RecordID = ?`, id).Scan(&encoded); err != nil {
			t.Fatal(err)
		}
		var events []struct {
			Name string          `json:"name"`
			Body json.RawMessage `json:"body"`
		}
		if json.Unmarshal([]byte(encoded), &events) != nil || len(events) != 2 || events[0].Name != "processed" || events[1].Name != "bounce" {
			t.Fatal("scenario was not preserved")
		}
		for _, event := range events {
			var data []map[string]any
			if json.Unmarshal(event.Body, &data) != nil || len(data) != 1 || data[0]["category"] != "release" || data[0]["run"] != "smoke" || data[0]["notification_id"] != tc.notification {
				t.Fatal("event metadata was not preserved")
			}
		}
	}
}

func TestEmailCallbackActivityIsScopedAndDeletedWithCapture(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	body := []byte("From: sender@example.test\r\nTo: first@example.test, second@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	id, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE email_callback_reports SET State = ?, Attempts = ? WHERE ID = (SELECT ID FROM email_callback_reports LIMIT 1)`, CallbackCompleted, `[{"event":"delivered","attempt":1,"outcome":"accepted","http_status":204}]`); err != nil {
		t.Fatal(err)
	}
	activity, err := ReadEmailCallbackActivity(ctx, LegacyEnvironmentID, id)
	if err != nil || activity.Total != 2 || activity.Pending != 1 || activity.Completed != 1 || activity.UpdatedAt == nil || len(activity.Recent) != 1 || activity.Recent[0].HTTPStatus != 204 {
		t.Fatalf("callback activity is incorrect: %+v, %v", activity, err)
	}
	other, err := ReadEmailCallbackActivity(ctx, "another-environment", id)
	if err != nil || other.Total != 0 {
		t.Fatal("callback activity crossed environment scope")
	}
	if err := DeleteEnvironmentRecord(ctx, "email", id, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"email_callback_jobs", "email_callback_reports"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("capture deletion left %s rows", table)
		}
	}
}

func TestEmailCallbackPolicyForAnotherEnvironmentDoesNotChangeCapture(t *testing.T) {
	emailCallbackWorkspace(t)
	policy := `{"targets":[{"environment_id":"another-environment","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
	if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody"), CallbackRecipients: []string{"invalid address"}}
	if _, err := StoreEmailCaptureInEnvironment(context.Background(), LegacyEnvironmentID, capture, nil); err != nil {
		t.Fatalf("an unrelated environment's policy changed capture behavior: %v", err)
	}
}

func TestEmailCallbackQueueCapacityRollsBackAndRecovers(t *testing.T) {
	emailCallbackWorkspace(t)
	query := `WITH RECURSIVE numbers(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM numbers WHERE n < ?) INSERT INTO email_callback_jobs (ID, RecordID, EnvironmentID, CallbackURL, Recipient, KeyFingerprint, Events, DelayMS, NextAt) SELECT printf('synthetic-%d', n), 'synthetic', ?, 'http://127.0.0.1/events', 'synthetic@example.test', '', '[]', 0, 0 FROM numbers`
	if _, err := db.Exec(query, maxEmailCallbackJobs, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); !errors.Is(err, ErrEmailCallbackQueueFull) {
		t.Fatalf("full queue returned %v", err)
	}
	if messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("full callback queue left a captured message")
	}
	var reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
		t.Fatal("full queue left a partial callback report")
	}
	if _, err := db.Exec(`DELETE FROM email_callback_jobs WHERE ID = 'synthetic-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatalf("queue did not recover after capacity became available: %v", err)
	}
}

func TestEmailCallbackPolicyFailureDoesNotStoreCapture(t *testing.T) {
	emailCallbackWorkspace(t)
	if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(`{"targets":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("unavailable callback policy returned %v", err)
	}
	if messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("unavailable callback policy left a captured message")
	}
}

func TestEmailCallbackRecoversAfterAmbiguousPolicyIsCorrected(t *testing.T) {
	emailCallbackWorkspace(t)
	path := config.ScopedEmailCallbackPolicyFile
	valid, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := strings.Replace(string(valid), `{"targets":`, `{"TARGETS":[],"targets":`, 1)
	if err := os.WriteFile(path, []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("ambiguous policy returned %v", err)
	}
	if messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("ambiguous policy left a captured message")
	}
	var jobs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("ambiguous policy left queued callbacks")
	}
	if err := os.WriteFile(path, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatalf("capture did not recover after policy correction: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatal("corrected policy did not queue the event")
	}
}

func TestEmailCallbackActivityRejectsCorruptReports(t *testing.T) {
	emailCallbackWorkspace(t)
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	id, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE email_callback_reports SET State = 'completed', Attempts = '[{"event":"delivered","attempt":1,"outcome":"secret-value"}]' WHERE RecordID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadEmailCallbackActivity(context.Background(), LegacyEnvironmentID, id); err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Fatal("corrupt callback activity was accepted or exposed")
	}
}

func TestEmailCallbackMigrationRollsBackAndRetries(t *testing.T) {
	previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
	config.TenantID, sqlDriver = "", "sqlite"
	var err error
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "email-callback-migration.db"))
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
	for _, query := range []string{
		`CREATE TABLE synthetic_email_callback_sentinel (Value TEXT NOT NULL)`,
		`INSERT INTO synthetic_email_callback_sentinel (Value) VALUES ('preserve')`,
		`DROP TRIGGER delete_email_callback_records`,
		`DROP TRIGGER delete_environment_email_callback_records`,
		`DROP TABLE email_callback_jobs`,
		`DROP TABLE email_callback_reports`,
		`DELETE FROM schemas WHERE Version = '4.23.0'`,
		`CREATE TRIGGER reject_email_callback_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.23.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("email callback migration accepted a marker failure")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('email_callback_jobs', 'email_callback_reports')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed migration left partial email callback tables")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_email_callback_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("email callback migration did not recover: %v", err)
	}
	var value string
	if err := db.QueryRow(`SELECT Value FROM synthetic_email_callback_sentinel`).Scan(&value); err != nil || value != "preserve" {
		t.Fatal("email callback migration changed existing data")
	}
}
