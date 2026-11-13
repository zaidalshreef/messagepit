package storage

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"modernc.org/sqlite"
)

func TestRejectedServiceCapturesRollBackAllEffects(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "capture-authorization.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("capture_authorization")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Capture authorization")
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
	const flow, owner = "transaction-flow", "synthetic-owner"
	observation, err := CreateCorrelationObservation(ctx, env, flow, owner)
	if err != nil {
		t.Fatal(err)
	}
	updates, stop, err := scopedevents.Subscribe(env)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	captures, stopCaptures, err := scopedevents.SubscribeCaptures(env)
	if err != nil {
		t.Fatal(err)
	}
	defer stopCaptures()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nX-MessagePit-Correlation-ID: " + flow + "\r\n\r\nSynthetic")
	type operation struct {
		name string
		run  func(ServiceToken) (string, error)
	}
	operations := []operation{
		{"email", func(token ServiceToken) (string, error) { return StoreServiceEmail(ctx, token, &message, nil) }},
		{"sms with callback", func(token ServiceToken) (string, error) {
			return StoreServiceSMS(ctx, token, "a", "b", "Synthetic", "account", flow, true)
		}},
		{"sms batch", func(token ServiceToken) (string, error) {
			ids, err := StoreServiceSMSBatch(ctx, token, "a", []string{"b", "c"}, "Synthetic", flow)
			if len(ids) == 0 {
				return "", err
			}
			return ids[0], err
		}},
		{"webhook", func(token ServiceToken) (string, error) {
			return StoreServiceWebhook(ctx, token, "POST", "/", "", map[string][]string{CorrelationHeader: {flow}}, []byte("Synthetic"), "text/plain", "")
		}},
	}
	token, _, err := IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := RevokeServiceToken(ctx, env, token.ID); err != nil {
		t.Fatal(err)
	}
	for _, operation := range operations {
		for _, identity := range []ServiceToken{token, {EnvironmentID: env}, {ID: token.ID}} {
			id, err := operation.run(identity)
			if id != "" || !errors.Is(err, ErrInvalidToken) {
				t.Errorf("%s accepted a revoked or incomplete identity: id=%q error=%v", operation.name, id, err)
			}
		}
	}
	for _, table := range []string{"mailbox", "mailbox_data", "sms_mailbox", "sms_callback_reports", "webhook_requests", "message_ownership", "capture_correlations"} {
		var count int
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&count); err != nil || count != 0 {
			t.Errorf("rejected captures left %s rows: %d, %v", table, count, err)
		}
	}
	got, err := GetCorrelationObservation(ctx, env, flow, owner, observation.ID)
	if err != nil || got.Email || got.SMS || got.Webhooks {
		t.Fatalf("rejected captures changed the observation: %+v, %v", got, err)
	}
	select {
	case <-updates:
		t.Fatal("rejected capture sent a change event")
	default:
	}
	select {
	case <-captures:
		t.Fatal("rejected capture sent a capture event")
	default:
	}
	active, _, err := IssueServiceToken(ctx, env, "active writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range operations {
		if id, err := operation.run(active); err != nil || id == "" {
			t.Fatalf("active %s capture failed: %v", operation.name, err)
		}
	}
	got, err = GetCorrelationObservation(ctx, env, flow, owner, observation.ID)
	if err != nil || !got.Email || !got.SMS || !got.Webhooks {
		t.Fatalf("committed captures did not update the observation: %+v, %v", got, err)
	}
	records, err := ListCorrelatedRecords(ctx, env, flow)
	if err != nil || len(records) != 5 {
		t.Fatalf("committed correlated captures: %d, %v", len(records), err)
	}
	var reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("sms_callback_reports")).Scan(&reports); err != nil || reports != 1 {
		t.Fatalf("committed SMS callback reports: %d, %v", reports, err)
	}
	for range 4 {
		select {
		case <-captures:
		default:
			t.Fatal("committed capture did not send its event")
		}
	}
}

func TestServiceCaptureWaitsForCommittedRevocation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "capture-lock.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("capture_lock")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Capture lock")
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
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic")
	operations := []struct {
		name string
		run  func(ServiceToken) error
	}{
		{"email", func(token ServiceToken) error { _, err := StoreServiceEmail(ctx, token, &message, nil); return err }},
		{"email batch", func(token ServiceToken) error {
			_, err := StoreServiceEmailBatch(ctx, token, [][]byte{message, message}, nil)
			return err
		}},
		{"sms", func(token ServiceToken) error {
			_, err := StoreServiceSMS(ctx, token, "a", "b", "Synthetic", "", "", false)
			return err
		}},
		{"sms batch", func(token ServiceToken) error {
			_, err := StoreServiceSMSBatch(ctx, token, "a", []string{"b", "c"}, "Synthetic", "")
			return err
		}},
		{"webhook", func(token ServiceToken) error {
			_, err := StoreServiceWebhook(ctx, token, "POST", "/", "", nil, []byte("Synthetic"), "text/plain", "")
			return err
		}},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			token, _, err := IssueServiceToken(ctx, env, operation.name, access.Developer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			if _, err := tx.ExecContext(ctx, `UPDATE `+tenant("service_tokens")+` SET Revoked = 1 WHERE ID = ?`, token.ID); err != nil {
				t.Fatal(err)
			}
			waits := db.Stats().WaitCount
			result := make(chan error, 1)
			go func() { result <- operation.run(token) }()
			deadline := time.NewTimer(5 * time.Second)
			defer deadline.Stop()
			tick := time.NewTicker(time.Millisecond)
			defer tick.Stop()
			for db.Stats().WaitCount == waits {
				select {
				case err := <-result:
					t.Fatalf("capture finished before revocation committed: %v", err)
				case <-deadline.C:
					t.Fatal("capture did not wait for the database connection")
				case <-tick.C:
				}
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-result:
				if !errors.Is(err, ErrInvalidToken) {
					t.Fatalf("capture after committed revocation: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("capture did not finish after revocation")
			}
		})
	}
	for _, table := range []string{"mailbox", "mailbox_data", "sms_mailbox", "webhook_requests", "message_ownership"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant(table)).Scan(&count); err != nil || count != 0 {
			t.Errorf("capture after committed revocation left %s rows: %d, %v", table, count, err)
		}
	}
}

func TestRevocationWaitsForAnActiveCaptureTransaction(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	function := fmt.Sprintf("devlab_capture_write_gate_%d", time.Now().UnixNano())
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		close(entered)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			return nil, errors.New("capture write gate timed out")
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "capture-write-lock.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("capture_write_lock")
	defer Close()
	defer releaseOnce.Do(func() { close(release) })
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Capture ordering")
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
	trigger := fmt.Sprintf(`CREATE TRIGGER capture_write_gate AFTER INSERT ON %s BEGIN SELECT %s(NEW.ID); END`, tenant("mailbox"), function)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic")
	captured := make(chan error, 1)
	go func() { _, err := StoreServiceEmail(ctx, token, &message, nil); captured <- err }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("capture did not enter its write transaction")
	}
	waits := db.Stats().WaitCount
	revoked := make(chan error, 1)
	go func() { revoked <- RevokeServiceToken(ctx, envs[0].ID, token.ID) }()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for db.Stats().WaitCount == waits {
		select {
		case err := <-revoked:
			t.Fatalf("revocation finished while the capture held the transaction: %v", err)
		case <-deadline.C:
			t.Fatal("revocation did not wait for the capture transaction")
		case <-tick.C:
		}
	}
	releaseOnce.Do(func() { close(release) })
	for name, result := range map[string]<-chan error{"capture": captured, "revocation": revoked} {
		select {
		case err := <-result:
			if err != nil {
				t.Fatalf("%s failed: %v", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not finish", name)
		}
	}
	items, err := ListEnvironmentMessages(envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("capture that committed before revocation: %d, %v", len(items), err)
	}
	if _, err := ActiveServiceToken(ctx, token.ID); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("credential remained active after revocation: %v", err)
	}
}
