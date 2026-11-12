package storage

import (
	"context"
	"errors"
	"testing"
)

func TestCombinedSearchDoesNotReturnPartialResults(t *testing.T) {
	setup("combined_search_failures")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Combined search errors")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	env := envs[0].ID
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: shared-marker\r\n\r\nSynthetic body")
	if _, err := StoreInEnvironment(ctx, env, &message, nil); err != nil {
		t.Fatal(err)
	}
	sms, err := StoreSMSInEnvironment(ctx, env, "a", "b", "shared-marker", "", "")
	if err != nil {
		t.Fatal(err)
	}
	hook, err := StoreWebhookInEnvironment(ctx, env, "POST", "/shared-marker", "", nil, []byte("synthetic"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ table, id string }{{"sms_mailbox", sms}, {"webhook_requests", hook}} {
		t.Run(tc.table, func(t *testing.T) {
			if _, err := db.Exec(`UPDATE `+tenant(tc.table)+` SET Read = ? WHERE ID = ?`, "synthetic-invalid-read", tc.id); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := db.Exec(`UPDATE `+tenant(tc.table)+` SET Read = 0 WHERE ID = ?`, tc.id); err != nil {
					t.Errorf("restore synthetic row: %v", err)
				}
			}()
			result, err := SearchEnvironmentCapturesContext(ctx, env, "shared-marker", "", 20)
			if !errors.Is(err, ErrUnreadableCapture) || result.Email != nil || result.SMS != nil || result.Webhooks != nil || result.EmailTotal != 0 || result.SMSTotal != 0 || result.WebhookTotal != 0 {
				t.Errorf("combined search returned partial data after an unreadable row: %+v, %v", result, err)
			}
		})
	}
	if _, err := SearchEnvironmentCapturesContext(ctx, "", "shared-marker", "", 20); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Errorf("empty environment returned %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if result, err := SearchEnvironmentCapturesContext(canceled, env, "shared-marker", "", 20); !errors.Is(err, context.Canceled) || result.Email != nil || result.SMS != nil || result.Webhooks != nil {
		t.Errorf("canceled search returned data or wrong error: %+v, %v", result, err)
	}
	result, err := SearchEnvironmentCapturesContext(ctx, env, "shared-marker", "", 20)
	if err != nil || len(result.Email) != 1 || result.EmailTotal != 1 || len(result.SMS) != 1 || result.SMSTotal != 1 || len(result.Webhooks) != 1 || result.WebhookTotal != 1 {
		t.Fatalf("search did not recover after errors and cancellation: %+v, %v", result, err)
	}
	empty, err := SearchEnvironmentCapturesContext(ctx, env, "no-such-marker", "", 20)
	if err != nil || empty.Email == nil || empty.SMS == nil || empty.Webhooks == nil || len(empty.Email)+len(empty.SMS)+len(empty.Webhooks) != 0 {
		t.Errorf("empty search did not return empty channel arrays: %+v, %v", empty, err)
	}
	for range 20 {
		if _, err := StoreInEnvironment(ctx, env, &message, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := StoreSMSInEnvironment(ctx, env, "a", "b", "shared-marker", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := StoreWebhookInEnvironment(ctx, env, "POST", "/shared-marker", "", nil, []byte("synthetic"), "text/plain", ""); err != nil {
			t.Fatal(err)
		}
	}
	result, err = SearchEnvironmentCapturesContext(ctx, env, "shared-marker", "", 20)
	if err != nil || len(result.Email) != 20 || result.EmailTotal != 21 || len(result.SMS) != 20 || result.SMSTotal != 21 || len(result.Webhooks) != 20 || result.WebhookTotal != 21 {
		t.Errorf("combined page limits or totals changed: email=%d/%d SMS=%d/%d webhooks=%d/%d error=%v", len(result.Email), result.EmailTotal, len(result.SMS), result.SMSTotal, len(result.Webhooks), result.WebhookTotal, err)
	}
}
