package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScheduledUniquePayloadIsSafeForLegacyWorker(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "legacy-queue.db"), "", false, false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nMessage-ID: <legacy-safe@example.test>\r\nSubject: Synthetic\r\n\r\nBody")}
	item, err := QueueStandaloneUniqueEmailCapture(context.Background(), capture, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var encoded string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, item.ID).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	// The previous worker rejects an empty capture list and leaves the job
	// queued; it must never process this job without the new duplicate policy.
	var legacy struct {
		Captures []EmailCapture `json:"captures"`
	}
	if err := json.Unmarshal([]byte(encoded), &legacy); err != nil || len(legacy.Captures) != 0 {
		t.Fatal("the previous worker could process a duplicate-sensitive job")
	}
}

func scheduledWorkspace(t *testing.T, local bool) (context.Context, string, ServiceToken) {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "queue.db"), "", local, !local, 0
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic queue")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Synthetic project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("fixture environment missing")
	}
	env := environments[0].ID
	if !local {
		return websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true}), env, ServiceToken{}
	}
	token, _, err := IssueServiceToken(ctx, env, "Synthetic queue writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role}), env, token
}

func scheduledFixtureCapture() []EmailCapture {
	return []EmailCapture{{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Queue fixture\r\n\r\nSynthetic")}}
}

func TestScheduledEmailAuthorizationLimitsAndRestart(t *testing.T) {
	actor, env, token := scheduledWorkspace(t, true)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC()
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_on_scheduled_insert AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueEmailCaptures(ctx, env, token.ID, scheduledFixtureCapture(), nil, due); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("in-flight credential change returned %v", err)
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 0 {
		t.Fatal("revoked enqueue was not rolled back")
	}
	if _, err := ActiveServiceToken(ctx, token.ID); err != nil {
		t.Fatal("enqueue rollback did not restore credential")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_on_scheduled_insert`); err != nil {
		t.Fatal(err)
	}
	item, err := QueueEmailCaptures(ctx, env, token.ID, scheduledFixtureCapture(), nil, due)
	if err != nil {
		t.Fatal(err)
	}
	if err := RevokeServiceToken(ctx, env, token.ID); err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 1 || list[0].ID != item.ID {
		t.Fatal("accepted queue item did not survive restart")
	}
	if err := processScheduledEmails(ctx, due); err != nil {
		t.Fatal(err)
	}
	if captures, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(captures) != 1 {
		t.Fatal("accepted work was lost after later token revocation")
	}

	writer, _, err := IssueServiceToken(ctx, env, "Replacement writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxScheduledEmails; i++ {
		_, err := db.Exec(`INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES (?, ?, ?, ?, '', '', 1, '{}', 2)`, fmt.Sprintf("limit-%03d", i), env, time.Now().UnixMilli(), due.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := QueueEmailCaptures(ctx, env, writer.ID, scheduledFixtureCapture(), nil, due); !errors.Is(err, ErrScheduledEmailLimit) {
		t.Fatalf("job limit returned %v", err)
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails WHERE ID = 'limit-000'`); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueEmailCaptures(ctx, env, writer.ID, scheduledFixtureCapture(), nil, due); err != nil {
		t.Fatalf("queue did not recover below item limit: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES ('byte-limit', ?, ?, ?, '', '', 1, '{}', ?)`, env, time.Now().UnixMilli(), due.UnixMilli(), MaxScheduledEmailBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueEmailCaptures(ctx, env, writer.ID, scheduledFixtureCapture(), nil, due); !errors.Is(err, ErrScheduledEmailLimit) {
		t.Fatalf("byte limit returned %v", err)
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails`); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueEmailCaptures(ctx, env, writer.ID, scheduledFixtureCapture(), nil, due); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, env); err != nil {
		t.Fatal(err)
	}
	if list, err := ListScheduledEmails(actor, env); err != nil || len(list) != 0 {
		t.Fatal("deleting an environment left scheduled payloads behind")
	}
}

func TestScheduledEmailCancellationAndWorkersAreAtomic(t *testing.T) {
	actor, env, _ := scheduledWorkspace(t, false)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		due := time.Now().Add(time.Hour)
		item, err := QueueEmailCaptures(ctx, env, "", scheduledFixtureCapture(), nil, due)
		if err != nil {
			t.Fatal(err)
		}
		before, err := ListEnvironmentMessages(env, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		cancelled := make(chan error, 1)
		processed := make(chan error, 1)
		go func() { <-start; cancelled <- CancelScheduledEmail(actor, env, item.ID) }()
		go func() { <-start; processed <- processScheduledEmails(ctx, due) }()
		close(start)
		cancelErr, processErr := <-cancelled, <-processed
		if processErr != nil {
			t.Fatalf("release failed: %v", processErr)
		}
		after, err := ListEnvironmentMessages(env, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case cancelErr == nil && len(after) == len(before):
		case errors.Is(cancelErr, ErrScheduledEmailNotFound) && len(after) == len(before)+1:
		default:
			t.Fatalf("cancel/release race left inconsistent captures: cancel=%v before=%d after=%d", cancelErr, len(before), len(after))
		}
		if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 0 {
			t.Fatal("race left a queued item")
		}
	}
	due := time.Now().Add(time.Hour)
	if _, err := QueueEmailCaptures(ctx, env, "", scheduledFixtureCapture(), nil, due); err != nil {
		t.Fatal(err)
	}
	before, err := ListEnvironmentMessages(env, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; results <- processScheduledEmails(ctx, due) }()
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	after, err := ListEnvironmentMessages(env, 0, 0, 100)
	if err != nil || len(after) != len(before)+1 {
		t.Fatal("two workers duplicated or lost a scheduled capture")
	}
}

func TestScheduledEmailWorkerAfterRestart(t *testing.T) {
	_, env, _ := scheduledWorkspace(t, false)
	ctx := context.Background()
	item, err := QueueEmailCaptures(ctx, env, "", scheduledFixtureCapture(), nil, time.Now().Add(1500*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 1 || list[0].ID != item.ID {
		t.Fatal("worker fixture was lost on restart")
	}
	StartScheduledEmailWorker()
	StartScheduledEmailWorker()
	deadline := time.Now().Add(6 * time.Second)
	for {
		captures, err := ListEnvironmentMessages(env, 0, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(captures) == 1 {
			break
		}
		if len(captures) > 1 || time.Now().After(deadline) {
			t.Fatalf("worker produced %d captures", len(captures))
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(1100 * time.Millisecond)
	if captures, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(captures) != 1 {
		t.Fatal("restarted worker duplicated the capture")
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 0 {
		t.Fatal("restarted worker did not clear the queue")
	}
}

func TestScheduledEmailMigrationFailureAndRetry(t *testing.T) {
	for _, prefix := range []string{"", "synthetic_"} {
		t.Run(prefix, func(t *testing.T) {
			previousDB, previousDriver, previousTenant := db, sqlDriver, config.TenantID
			config.TenantID, sqlDriver = prefix, "sqlite"
			var err error
			db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "queue-migration.db"))
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() { _ = db.Close(); db, sqlDriver, config.TenantID = previousDB, previousDriver, previousTenant }()
			if err := dbApplySchemas(); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{
				fmt.Sprintf(`INSERT INTO %s (ID, Name, Created) VALUES ('existing', 'Preserve', 1)`, tenant("team_groups")),
				fmt.Sprintf(`DROP TRIGGER %s`, tenant("delete_environment_scheduled_emails")),
				fmt.Sprintf(`DROP TABLE %s`, tenant("scheduled_emails")),
				fmt.Sprintf(`DELETE FROM %s WHERE Version IN ('4.20.0', '4.21.0')`, tenant("schemas")),
				fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version = '4.20.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("reject_queue_marker"), tenant("schemas")),
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if err := dbApplySchemas(); err == nil {
				t.Fatal("migration accepted injected failure")
			}
			var tables, markers int
			if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, tenant("scheduled_emails")).Scan(&tables); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Version = '4.20.0'`, tenant("schemas"))).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if tables != 0 || markers != 0 {
				t.Fatal("failed migration left a table or marker")
			}
			if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %s`, tenant("reject_queue_marker"))); err != nil {
				t.Fatal(err)
			}
			if err := dbApplySchemas(); err != nil {
				t.Fatalf("migration retry failed: %v", err)
			}
			var name string
			if err := db.QueryRow(fmt.Sprintf(`SELECT Name FROM %s WHERE ID='existing'`, tenant("team_groups"))).Scan(&name); err != nil || name != "Preserve" {
				t.Fatal("migration changed existing data")
			}
		})
	}
}
