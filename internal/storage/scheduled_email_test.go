package storage

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScheduledEmailLifecycle(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-email.db"))
	config.LocalAuth, config.OpenWorkspace, config.MaxMessages = false, true, 0
	setup("scheduled_email")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Scheduled fixture")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Other"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("fixture environment missing")
		}
		environments = append(environments, items[0].ID)
	}
	env := environments[0]
	actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	bodies := []EmailCapture{
		{Body: []byte("From: sender@example.test\r\nTo: first@example.test\r\nSubject: Scheduled first\r\nMessage-ID: <scheduled@example.test>\r\n\r\nFirst synthetic message"), CaptureMetadata: map[string]string{"case": "scheduled-one"}, Tags: []string{"scheduled-tag"}},
		{Body: []byte("From: sender@example.test\r\nTo: second@example.test\r\nSubject: Scheduled second\r\nMessage-ID: <scheduled@example.test>\r\n\r\nSecond synthetic message")},
	}
	item, err := QueueEmailCaptures(ctx, env, "", bodies, nil, due)
	if err != nil || item.ID == "" || item.Count != 2 {
		t.Fatalf("queue capture failed: %v", err)
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 1 || list[0].ID != item.ID {
		t.Fatal("queued message is not visible in its environment")
	}
	if list, err := ListScheduledEmails(ctx, environments[1]); err != nil || len(list) != 0 {
		t.Fatal("queue crossed environments")
	}
	if items, err := ListEnvironmentMessages(env, 0, 0, 10); err != nil || len(items) != 0 {
		t.Fatal("message was captured before its due time")
	}
	if err := processScheduledEmails(ctx, due.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := CancelScheduledEmail(actor, environments[1], item.ID); err == nil {
		t.Fatal("another environment canceled the queued message")
	}
	if err := CancelScheduledEmail(actor, env, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err != nil {
		t.Fatal(err)
	}
	if items, _ := ListEnvironmentMessages(env, 0, 0, 10); len(items) != 0 {
		t.Fatal("a canceled message was captured")
	}
	if _, err := QueueEmailCaptures(ctx, env, "", bodies, nil, due); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_scheduled_second BEFORE INSERT ON %s WHEN (SELECT COUNT(*) FROM %s) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("mailbox"), tenant("mailbox"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err == nil {
		t.Fatal("injected failure was not reported")
	}
	if items, _ := ListEnvironmentMessages(env, 0, 0, 10); len(items) != 0 {
		t.Fatal("failed release left a partial batch")
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 1 || list[0].Attempts == 0 {
		t.Fatal("failed release was not retained for retry")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_scheduled_second`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	items, err := ListEnvironmentMessages(env, 0, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatal("retry did not capture the entire batch")
	}
	for _, summary := range items {
		raw, err := GetMessageRaw(summary.ID)
		if err != nil || (!bytes.Equal(raw, bodies[0].Body) && !bytes.Equal(raw, bodies[1].Body)) {
			t.Fatal("scheduled MIME changed during capture")
		}
	}
	if list, err := ListScheduledEmails(ctx, env); err != nil || len(list) != 0 {
		t.Fatal("released batch remained queued")
	}
}
