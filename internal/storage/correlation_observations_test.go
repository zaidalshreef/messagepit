package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestCorrelationObservationsRetainScopedChannelPresence(t *testing.T) {
	setup("observation_presence")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Observations")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"A", "B"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("environments: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	env, other := environments[0], environments[1]
	const flow, owner = "observation-flow", "owner-a"
	email := []byte("From: a@example.test\r\nTo: b@example.test\r\nX-MessagePit-Correlation-ID: observation-flow\r\n\r\nSynthetic")
	emailID, err := StoreInEnvironment(ctx, env, &email, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMSInEnvironment(ctx, other, "a", "b", "other environment", "", flow); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMSInEnvironment(ctx, env, "a", "b", "other flow", "", "other-flow"); err != nil {
		t.Fatal(err)
	}
	observation, err := CreateCorrelationObservation(ctx, env, flow, owner)
	if err != nil {
		t.Fatal(err)
	}
	if !observation.Email || observation.SMS || observation.Webhooks {
		t.Fatalf("initial scoped presence: %+v", observation)
	}
	for _, scope := range [][3]string{{other, flow, owner}, {env, "other-flow", owner}, {env, flow, "owner-b"}} {
		if _, err := GetCorrelationObservation(ctx, scope[0], scope[1], scope[2], observation.ID); !errors.Is(err, ErrObservationNotFound) {
			t.Fatalf("scope escaped: %v", err)
		}
		if err := DeleteCorrelationObservation(ctx, scope[0], scope[1], scope[2], observation.ID); !errors.Is(err, ErrObservationNotFound) {
			t.Fatalf("scope deleted observation: %v", err)
		}
	}
	smsIDs, err := StoreSMSBatchInEnvironment(ctx, env, "a", []string{"b", "c"}, "Synthetic", flow)
	if err != nil {
		t.Fatal(err)
	}
	hookID, err := StoreWebhookInEnvironment(ctx, env, "POST", "/", "", map[string][]string{CorrelationHeader: {flow}}, []byte("Synthetic"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []struct{ kind, id string }{{"email", emailID}, {"sms", smsIDs[0]}, {"sms", smsIDs[1]}, {"webhook", hookID}} {
		if err := DeleteEnvironmentRecord(ctx, record.kind, record.id, env); err != nil {
			t.Fatal(err)
		}
	}
	got, err := GetCorrelationObservation(ctx, env, flow, owner, observation.ID)
	if err != nil || !got.Email || !got.SMS || !got.Webhooks {
		t.Fatalf("deleted captures lost presence: %+v %v", got, err)
	}
	if err := DeleteCorrelationObservation(ctx, env, flow, owner, observation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := GetCorrelationObservation(ctx, env, flow, owner, observation.ID); !errors.Is(err, ErrObservationNotFound) {
		t.Fatalf("deleted observation readable: %v", err)
	}
}

func TestCorrelationObservationUpdateFailureRollsBackCapture(t *testing.T) {
	setup("observation_rollback")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Rollback")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "A")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	env := envs[0].ID
	observation, err := CreateCorrelationObservation(ctx, env, "rollback-flow", "owner")
	if err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_observation_update BEFORE UPDATE ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("correlation_observations"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMSBatchInEnvironment(ctx, env, "a", []string{"b", "c"}, "Synthetic", "rollback-flow"); err == nil {
		t.Fatal("capture succeeded without recording observation")
	}
	records, err := ListCorrelatedRecords(ctx, env, "rollback-flow")
	if err != nil || len(records) != 0 {
		t.Fatalf("failed capture was committed: %+v %v", records, err)
	}
	got, err := GetCorrelationObservation(ctx, env, "rollback-flow", "owner", observation.ID)
	if err != nil || got.SMS {
		t.Fatalf("failed capture changed observation: %+v %v", got, err)
	}
}

func TestCorrelationObservationSerializesWithUncommittedCapture(t *testing.T) {
	setup("observation_concurrent")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Concurrent")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "A")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	env := envs[0].ID
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertSMS(ctx, tx, "concurrent-sms", "a", "b", "Synthetic", "", "", time.Now().UnixMilli(), false); err != nil {
		t.Fatal(err)
	}
	if err := addOwnership(ctx, tx, "sms", "concurrent-sms", env, "concurrent-flow"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		observation CorrelationObservation
		err         error
	}
	started, done := make(chan struct{}), make(chan result, 1)
	go func() {
		close(started)
		observation, err := CreateCorrelationObservation(ctx, env, "concurrent-flow", "owner")
		done <- result{observation, err}
	}()
	<-started
	select {
	case <-done:
		t.Fatal("observation completed before the capture committed")
	case <-time.After(25 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || !got.observation.SMS {
		t.Fatalf("committed capture missed by initial observation: %+v %v", got.observation, got.err)
	}
}

func TestCorrelationObservationTracksCapturesAcrossClockChanges(t *testing.T) {
	setup("observation_clock")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Clock")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "A")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	env := envs[0].ID
	observation, err := CreateCorrelationObservation(ctx, env, "clock-flow", "owner")
	if err != nil {
		t.Fatal(err)
	}
	query := `UPDATE ` + tenant("correlation_observations") + ` SET Expires = ? WHERE ID = ?`
	if _, err := db.Exec(query, time.Now().Add(-time.Minute).UnixMilli(), observation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMSInEnvironment(ctx, env, "a", "b", "Synthetic", "", "clock-flow"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(query, time.Now().Add(time.Minute).UnixMilli(), observation.ID); err != nil {
		t.Fatal(err)
	}
	got, err := GetCorrelationObservation(ctx, env, "clock-flow", "owner", observation.ID)
	if err != nil || !got.SMS {
		t.Fatalf("clock change hid a captured SMS: %+v %v", got, err)
	}
}

func TestCorrelationObservationsExpireAndHaveBoundedCapacity(t *testing.T) {
	setup("observation_limits")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Limits")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "A")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	env := envs[0].ID
	var first CorrelationObservation
	for i := 0; i < maxObservationsPerEnvironment; i++ {
		observation, err := CreateCorrelationObservation(ctx, env, "limit-flow", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = observation
		}
	}
	if _, err := CreateCorrelationObservation(ctx, env, "limit-flow", "owner"); !errors.Is(err, ErrObservationCapacity) {
		t.Fatalf("capacity not enforced: %v", err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("correlation_observations")+` SET Expires = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := GetCorrelationObservation(ctx, env, "limit-flow", "owner", first.ID); !errors.Is(err, ErrObservationNotFound) {
		t.Fatalf("expired observation readable: %v", err)
	}
	if _, err := CreateCorrelationObservation(ctx, env, "limit-flow", "owner"); err != nil {
		t.Fatalf("expired capacity not reclaimed: %v", err)
	}
	if err := PruneCorrelationObservations(ctx, time.Now().Add(11*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("correlation_observations")).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expired observations retained: %d %v", remaining, err)
	}
	// Fill the database-wide limit from other scopes, leaving this environment
	// empty, so its per-environment limit cannot mask the global limit.
	epoch, err := observationEpoch()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	query := `INSERT INTO ` + tenant("correlation_observations") + ` (ID, EnvironmentID, CorrelationID, Owner, Epoch, Expires) VALUES (?, ?, ?, ?, ?, ?)`
	for i := 0; i < maxObservations; i++ {
		if _, err := tx.ExecContext(ctx, query, fmt.Sprintf("fixture-%d", i), fmt.Sprintf("other-%d", i/maxObservationsPerEnvironment), "limit-flow", "owner", epoch, time.Now().Add(time.Minute).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateCorrelationObservation(ctx, env, "limit-flow", "owner"); !errors.Is(err, ErrObservationCapacity) {
		t.Fatalf("database-wide capacity not enforced: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM `+tenant("correlation_observations")+` WHERE ID = ?`, "fixture-0"); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateCorrelationObservation(ctx, env, "limit-flow", "owner"); err != nil {
		t.Fatalf("released database-wide capacity not available: %v", err)
	}
}

func TestCorrelationObservationDoesNotSurviveDatabaseReopen(t *testing.T) {
	previousDB, previousTenant := config.Database, config.TenantID
	t.Cleanup(func() { config.Database, config.TenantID = previousDB, previousTenant })
	config.Database = filepath.Join(t.TempDir(), "observations.db")
	config.TenantID = ""
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Restart")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "A")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	observation, err := CreateCorrelationObservation(ctx, envs[0].ID, "restart-flow", "owner")
	if err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	if _, err := GetCorrelationObservation(ctx, envs[0].ID, "restart-flow", "owner", observation.ID); !errors.Is(err, ErrObservationNotFound) {
		t.Fatalf("observation survived reopen: %v", err)
	}
	if _, err := os.Stat(config.Database); err != nil {
		t.Fatal(err)
	}
}
