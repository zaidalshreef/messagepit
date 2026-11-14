package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/websession"
)

const inboundFixtureID = "12345678-1234-4234-8234-123456789abc"

func incomingEmailJob(t *testing.T, record, environment, origin, token string) EmailCallbackJob {
	t.Helper()
	body, err := json.Marshal(IncomingEmailEvent{EventID: inboundFixtureID, Digest: strings.Repeat("a", 64), Origin: origin, TokenID: token})
	if err != nil {
		t.Fatal(err)
	}
	return EmailCallbackJob{
		ID: inboundFixtureID, RecordID: record, EnvironmentID: environment,
		CallbackURL: "http://127.0.0.1:19081/incoming", Recipient: "person+case@example.test",
		Events: []mailevents.PreparedEvent{{Name: IncomingEmailEventName, Body: body}},
	}
}

func TestIncomingEmailCallbackRejectsUnknownPayloadVersion(t *testing.T) {
	ctx, record := inboundEmailFixture(t)
	job := incomingEmailJob(t, record, LegacyEnvironmentID, CallbackOriginOpen, "")
	var event IncomingEmailEvent
	if err := json.Unmarshal(job.Events[0].Body, &event); err != nil {
		t.Fatal(err)
	}
	event.PayloadVersion = inboundemail.PayloadVersion(99)
	job.Events[0].Body, _ = json.Marshal(event)
	if _, ok := ParseIncomingEmailCallback(&job); ok {
		t.Fatal("unknown payload version was accepted")
	}
	if err := QueueIncomingEmailCallback(ctx, job); err == nil {
		t.Fatal("unknown payload version was queued")
	}
}

func inboundEmailFixture(t *testing.T) (context.Context, string) {
	t.Helper()
	emailCallbackWorkspace(t)
	config.ScopedEmailCallbackPolicyFile = ""
	raw := []byte("From: sender@example.test\r\nTo: person@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic body")
	id, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
	return actor, id
}

func TestIncomingEmailCallbackUsesExistingQueueAndActivity(t *testing.T) {
	ctx, record := inboundEmailFixture(t)
	job := incomingEmailJob(t, record, LegacyEnvironmentID, CallbackOriginOpen, "")
	if err := QueueIncomingEmailCallback(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := ClaimEmailCallbackJob(ctx, time.Now().Add(time.Second))
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatalf("could not claim incoming callback: %v", err)
	}
	event, ok := ParseIncomingEmailCallback(claimed)
	if !ok || event.EventID != job.ID || event.Origin != CallbackOriginOpen || event.Digest != strings.Repeat("a", 64) {
		t.Fatal("queued incoming callback metadata changed")
	}
	if err := MarkEmailCallbackRunning(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	attempt := EmailCallbackAttempt{Event: IncomingEmailEventName, Attempt: 1, Outcome: CallbackHTTPError, HTTPStatus: 503}
	if done, err := RecordEmailCallbackAttempt(ctx, claimed, attempt, true, time.Now()); err != nil || done {
		t.Fatalf("retry was not recorded: %v", err)
	}
	attempt = EmailCallbackAttempt{Event: IncomingEmailEventName, Attempt: 2, Outcome: CallbackAccepted, HTTPStatus: 200}
	if done, err := RecordEmailCallbackAttempt(ctx, claimed, attempt, false, time.Now()); err != nil || !done {
		t.Fatalf("successful retry did not complete: %v", err)
	}
	activity, err := ReadEmailCallbackActivity(ctx, LegacyEnvironmentID, record)
	if err != nil || activity.Total != 1 || activity.Completed != 1 || len(activity.Recent) != 2 {
		t.Fatalf("incoming activity was not retained: %+v %v", activity, err)
	}
	encoded, err := json.Marshal(activity)
	if err != nil || strings.Contains(string(encoded), "person+") || strings.Contains(string(encoded), "/incoming") || strings.Contains(string(encoded), "Synthetic body") {
		t.Fatal("activity exposed private callback contents")
	}
	if err := DeleteEnvironmentRecord(ctx, "email", record, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports WHERE ID = ?`, job.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("deleting the capture did not clean up its incoming activity")
	}
}

func TestIncomingEmailCallbackRejectsWrongScopeAndRevokedWriter(t *testing.T) {
	ctx, record := inboundEmailFixture(t)
	group, err := CreateGroup(ctx, "Other group")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Other project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("other environment missing")
	}
	job := incomingEmailJob(t, record, envs[0].ID, CallbackOriginOpen, "")
	if err := QueueIncomingEmailCallback(ctx, job); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("cross-environment record accepted: %v", err)
	}
	viewer, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role})
	job = incomingEmailJob(t, record, LegacyEnvironmentID, CallbackOriginService, viewer.ID)
	if err := QueueIncomingEmailCallback(actor, job); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("viewer queued an incoming callback: %v", err)
	}
	writer, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	actor = websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: writer.ID, EnvironmentID: writer.EnvironmentID, Role: writer.Role})
	job = incomingEmailJob(t, record, LegacyEnvironmentID, CallbackOriginService, writer.ID)
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_incoming_writer AFTER INSERT ON email_callback_jobs BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, writer.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if err := QueueIncomingEmailCallback(actor, job); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked writer queued a callback: %v", err)
	}
	var jobs, reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("rejected authorization left queued work")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
		t.Fatal("rejected authorization left callback activity")
	}
}

func TestIncomingEmailCallbackRollsBackSkippedWrites(t *testing.T) {
	ctx, record := inboundEmailFixture(t)
	job := incomingEmailJob(t, record, LegacyEnvironmentID, CallbackOriginOpen, "")
	for _, table := range []string{"email_callback_reports", "email_callback_jobs"} {
		trigger := `CREATE TRIGGER skip_incoming BEFORE INSERT ON ` + table + ` BEGIN SELECT RAISE(IGNORE); END`
		if _, err := db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if err := QueueIncomingEmailCallback(ctx, job); err == nil {
			t.Fatalf("skipped %s write was accepted", table)
		}
		if _, err := db.Exec(`DROP TRIGGER skip_incoming`); err != nil {
			t.Fatal(err)
		}
		var jobs, reports int
		if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
			t.Fatalf("skipped %s left queued work", table)
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
			t.Fatalf("skipped %s left activity", table)
		}
	}
	if err := QueueIncomingEmailCallback(ctx, job); err != nil {
		t.Fatalf("queue did not recover after faults: %v", err)
	}
}

func TestEmailCallbackSkippedReportRollsBackCapture(t *testing.T) {
	emailCallbackWorkspace(t)
	if _, err := db.Exec(`CREATE TRIGGER skip_email_report BEFORE INSERT ON email_callback_reports BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &raw, nil); err == nil {
		t.Fatal("capture succeeded without its callback report")
	}
	for _, table := range []string{"mailbox", "email_callback_reports", "email_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("skipped report left data in %s", table)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER skip_email_report`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &raw, nil); err != nil {
		t.Fatalf("capture did not recover after report failure: %v", err)
	}
}

func TestIncomingEmailCallbackQueueCapacityRollsBackAndRecovers(t *testing.T) {
	ctx, record := inboundEmailFixture(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	statement, err := tx.Prepare(`INSERT INTO email_callback_jobs (ID, RecordID, EnvironmentID, CallbackURL, Recipient, KeyFingerprint, Events, DelayMS, NextAt) VALUES (?, ?, ?, ?, ?, '', '[]', 0, 0)`)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	for i := 0; i < maxEmailCallbackJobs; i++ {
		if _, err := statement.Exec(fmt.Sprintf("synthetic-%d", i), record, LegacyEnvironmentID, "http://127.0.0.1:19081/incoming", "receiver@example.test"); err != nil {
			statement.Close()
			tx.Rollback()
			t.Fatal(err)
		}
	}
	statement.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	job := incomingEmailJob(t, record, LegacyEnvironmentID, CallbackOriginOpen, "")
	if err := QueueIncomingEmailCallback(ctx, job); !errors.Is(err, ErrEmailCallbackQueueFull) {
		t.Fatalf("full callback queue returned %v", err)
	}
	var reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
		t.Fatal("full queue left a partial activity record")
	}
	if _, err := db.Exec(`DELETE FROM email_callback_jobs WHERE ID = 'synthetic-0'`); err != nil {
		t.Fatal(err)
	}
	if err := QueueIncomingEmailCallback(ctx, job); err != nil {
		t.Fatalf("queue did not recover after capacity was freed: %v", err)
	}
}
