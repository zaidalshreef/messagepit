package storage

import (
	"context"
	"fmt"
	"testing"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestScopedSMSBatchIsAtomicAndPublishesAfterCommit(t *testing.T) {
	setup("sms_batch")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Batch test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Batch test")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("project fixture has no default environment")
	}
	environment := envs[0].ID
	for _, invalid := range []struct {
		environment string
		recipients  []string
		correlation string
	}{
		{"", []string{"+15550000001"}, ""},
		{"missing", []string{"+15550000001"}, ""},
		{environment, nil, ""},
		{environment, []string{"+15550000001"}, "invalid correlation id"},
	} {
		if _, err := StoreSMSBatchInEnvironment(ctx, invalid.environment, "MIM", invalid.recipients, "Synthetic", invalid.correlation); err == nil {
			t.Fatal("batch accepted invalid scope or input")
		}
	}
	events, unsubscribe, err := scopedevents.SubscribeCaptures(environment)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	trigger := fmt.Sprintf(`CREATE TRIGGER reject_synthetic_recipient BEFORE INSERT ON %s WHEN NEW.ToNumber = '+15550000002' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("sms_mailbox"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	recipients := []string{"+15550000001", "+15550000002", "+15550000003"}
	if _, err := StoreSMSBatchInEnvironment(ctx, environment, "MIM", recipients, "Synthetic code: 123456", "batch-123"); err == nil {
		t.Fatal("batch accepted an injected storage failure")
	}
	items, err := ListEnvironmentSMS(environment, 0, 10)
	if err != nil || len(items) != 0 {
		t.Fatal("failed batch left partial SMS captures")
	}
	select {
	case <-events:
		t.Fatal("failed batch published an event")
	default:
	}
	if _, err := db.Exec(`DROP TRIGGER reject_synthetic_recipient`); err != nil {
		t.Fatal(err)
	}
	ids, err := StoreSMSBatchInEnvironment(ctx, environment, "MIM", recipients, "Synthetic code: 123456", "batch-123")
	if err != nil || len(ids) != len(recipients) {
		t.Fatalf("batch retry did not capture every recipient: %v", err)
	}
	items, err = ListEnvironmentSMS(environment, 0, 10)
	if err != nil || len(items) != len(recipients) {
		t.Fatal("committed batch is incomplete")
	}
	remaining := make(map[string]bool, len(recipients))
	for _, recipient := range recipients {
		remaining[recipient] = true
	}
	for _, item := range items {
		if item.From != "MIM" || item.Body != "Synthetic code: 123456" || !remaining[item.To] {
			t.Fatal("batch stored unexpected message fields")
		}
		delete(remaining, item.To)
	}
	legacy, err := ListEnvironmentSMS(LegacyEnvironmentID, 0, 10)
	if err != nil || len(legacy) != 0 {
		t.Fatal("batch escaped into the legacy environment")
	}
	correlated, err := ListCorrelatedRecords(ctx, environment, "batch-123")
	if err != nil || len(correlated) != len(recipients) {
		t.Fatal("batch correlation is incomplete")
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for range ids {
		select {
		case event := <-events:
			if event.Kind != "sms" || !want[event.ID] {
				t.Fatal("batch published an unexpected capture event")
			}
			delete(want, event.ID)
		default:
			t.Fatal("committed batch did not publish a capture event")
		}
	}
	if len(want) != 0 {
		t.Fatal("batch omitted a capture event")
	}
}
