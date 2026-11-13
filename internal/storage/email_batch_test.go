package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestEmailBatchPreservesRawMessagesWithCompression(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression
	})
	for _, compression := range []int{0, 1} {
		t.Run(fmt.Sprintf("compression-%d", compression), func(t *testing.T) {
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-batch.db"))
			config.LocalAuth, config.OpenWorkspace, config.Compression = false, true, compression
			setup("email_batch_raw")
			defer Close()
			ctx := context.Background()
			group, err := CreateGroup(ctx, "Email batch raw")
			if err != nil {
				t.Fatal(err)
			}
			project, err := CreateProject(ctx, group.ID, "Project")
			if err != nil {
				t.Fatal(err)
			}
			envs, err := ListProjectEnvironments(ctx, project.ID)
			if err != nil || len(envs) != 1 {
				t.Fatalf("environment: %v", err)
			}
			bodies := [][]byte{testTextEmail, testMimeEmail}
			ids, err := StoreEmailBatchInEnvironment(ctx, envs[0].ID, bodies, nil)
			if err != nil || len(ids) != len(bodies) {
				t.Fatalf("batch capture: ids=%d error=%v", len(ids), err)
			}
			for i, id := range ids {
				raw, err := GetMessageRaw(id)
				if err != nil || !bytes.Equal(raw, bodies[i]) {
					t.Fatalf("message %d changed: %v", i, err)
				}
			}
		})
	}
}

func TestEmailBatchCommitFailureRollsBackAndReleasesConnection(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-batch-commit.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("email_batch_commit")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Email batch commit")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	token, _, err := IssueServiceToken(ctx, envs[0].ID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`PRAGMA foreign_keys = ON`,
		`CREATE TABLE ` + tenant("batch_test_parent") + ` (ID INTEGER PRIMARY KEY)`,
		`CREATE TABLE ` + tenant("batch_test_child") + ` (ParentID INTEGER REFERENCES ` + tenant("batch_test_parent") + `(ID) DEFERRABLE INITIALLY DEFERRED)`,
		`CREATE TRIGGER batch_commit_failure AFTER INSERT ON ` + tenant("mailbox") + ` BEGIN INSERT INTO ` + tenant("batch_test_child") + ` (ParentID) VALUES (123); END`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	bodies := [][]byte{[]byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic")}
	if _, err := StoreServiceEmailBatch(ctx, token, bodies, nil); err == nil {
		t.Fatal("batch committed despite the deferred constraint failure")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for _, table := range []string{"mailbox", "mailbox_data", "message_ownership", "batch_test_child"} {
		var count int
		if err := db.QueryRowContext(queryCtx, `SELECT COUNT(*) FROM `+tenant(table)).Scan(&count); err != nil || count != 0 {
			t.Errorf("failed commit left %s rows or a blocked connection: %d, %v", table, count, err)
		}
	}
	if _, err := db.ExecContext(queryCtx, `DROP TRIGGER batch_commit_failure`); err != nil {
		t.Fatal(err)
	}
	if ids, err := StoreServiceEmailBatch(queryCtx, token, bodies, nil); err != nil || len(ids) != 1 {
		t.Fatalf("retry after commit failure: ids=%d error=%v", len(ids), err)
	}
}

func TestServiceEmailBatchRollsBackCredentialChanges(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-batch-auth.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("email_batch_auth")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Email batch")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	env := envs[0].ID
	token, _, err := IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const flow, owner = "email-batch", "synthetic-owner"
	observation, err := CreateCorrelationObservation(ctx, env, flow, owner)
	if err != nil {
		t.Fatal(err)
	}
	events, stop, err := scopedevents.SubscribeCaptures(env)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	bodies := [][]byte{
		[]byte("From: a@example.test\r\nTo: first@example.test\r\nX-MessagePit-Correlation-ID: " + flow + "\r\n\r\nSynthetic"),
		[]byte("From: a@example.test\r\nTo: second@example.test\r\nX-MessagePit-Correlation-ID: " + flow + "\r\n\r\nSynthetic"),
	}
	for _, mutation := range []string{"Revoked = 1", "Expires = 0"} {
		trigger := fmt.Sprintf(`CREATE TRIGGER change_batch_token AFTER INSERT ON %s WHEN instr(NEW.Metadata, 'second@example.test') > 0 BEGIN UPDATE %s SET %s; END`, tenant("mailbox"), tenant("service_tokens"), mutation)
		if _, err := db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		ids, err := StoreServiceEmailBatch(ctx, token, bodies, nil)
		if len(ids) != 0 || !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("batch accepted changed credential: ids=%d error=%v", len(ids), err)
		}
		if _, err := ActiveServiceToken(ctx, token.ID); err != nil {
			t.Fatalf("rolled-back token mutation persisted: %v", err)
		}
		if _, err := db.Exec(`DROP TRIGGER change_batch_token`); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"mailbox", "mailbox_data", "message_ownership", "capture_correlations"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant(table)).Scan(&count); err != nil || count != 0 {
			t.Errorf("rejected batches left %s rows: %d, %v", table, count, err)
		}
	}
	got, err := GetCorrelationObservation(ctx, env, flow, owner, observation.ID)
	if err != nil || got.Email {
		t.Fatalf("rejected batch changed observation: %+v, %v", got, err)
	}
	select {
	case <-events:
		t.Fatal("rejected batch emitted a capture event")
	default:
	}
	ids, err := StoreServiceEmailBatch(ctx, token, bodies, nil)
	if err != nil || len(ids) != 2 {
		t.Fatalf("batch retry failed: ids=%d error=%v", len(ids), err)
	}
	for range ids {
		select {
		case event := <-events:
			if event.Kind != "email" {
				t.Fatal("unexpected capture event")
			}
		default:
			t.Fatal("committed batch did not emit a capture event")
		}
	}
}

func TestServiceEmailBatchCancellationWhileWaitingForDatabase(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-batch-cancel.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("email_batch_cancel")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Email batch cancellation")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	token, _, err := IssueServiceToken(ctx, envs[0].ID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	waits := db.Stats().WaitCount
	operation, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := StoreServiceEmailBatch(operation, token, [][]byte{[]byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic")}, nil)
		result <- err
	}()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for db.Stats().WaitCount == waits {
		select {
		case err := <-result:
			t.Fatalf("batch ended before waiting: %v", err)
		case <-deadline.C:
			t.Fatal("batch did not wait for the database")
		case <-tick.C:
		}
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled batch returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled batch did not stop")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	items, err := ListEnvironmentMessages(envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 0 {
		t.Fatalf("canceled batch left %d captures: %v", len(items), err)
	}
}
