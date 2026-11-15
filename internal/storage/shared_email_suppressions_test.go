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
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func sharedSuppressionFixture(t *testing.T, mode string) (clientLifecycleFixture, string, []EmailCapture) {
	t.Helper()
	f := newClientLifecycleFixture(t, mode)
	if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test", `"blind@tag"@example.test`}, false); err != nil {
		t.Fatal(err)
	}
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	path := filepath.Join(t.TempDir(), "policy.json")
	policy := fmt.Sprintf(`{"targets":[{"environment_id":%q,"url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`, f.env)
	if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
	body := []byte("From: sender@example.test\r\nTo: good@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	captures := []EmailCapture{
		{Body: body, CallbackRecipients: []string{"good@example.test"}},
		{Body: body, CallbackRecipients: []string{"good@example.test", "blocked@EXAMPLE.test"}},
		{Body: body, CallbackRecipients: []string{`"blind@tag"@EXAMPLE.test`}},
	}
	return f, f.token.ID, captures
}

func sharedSuppressionCounts(t *testing.T, expected map[string]int) {
	t.Helper()
	for table, want := range expected {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s count %d, wanted %d: %v", table, count, want, err)
		}
	}
}

func TestSharedSuppressionRejectsWholeCaptureBatch(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, mode)
			events, stop, err := scopedevents.SubscribeCaptures(f.env)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			if err := StoreEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures, nil); !errors.Is(err, ErrEmailRecipientSuppressed) {
				t.Fatalf("mixed batch was not rejected: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "mailbox_data": 0, "message_ownership": 0, "email_callback_jobs": 0, "email_callback_reports": 0, "scheduled_emails": 0})
			select {
			case <-events:
				t.Fatal("rejected batch emitted a capture notification")
			default:
			}
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test", `"blind@tag"@example.test`}, true); err != nil {
				t.Fatal(err)
			}
			if err := StoreEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures, nil); err != nil {
				t.Fatalf("batch did not recover after removal: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 3, "message_ownership": 3, "email_callback_jobs": 4})
		})
	}
}

func TestSharedSuppressionScheduledAtSubmission(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, mode)
			due := time.Now().UTC().Add(time.Hour).Truncate(time.Millisecond)
			item, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures, nil, due)
			if !errors.Is(err, ErrEmailRecipientSuppressed) || item.ID != "" {
				t.Fatalf("mixed scheduled batch was not rejected: %#v, %v", item, err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "message_ownership": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test", `"blind@tag"@example.test`}, true); err != nil {
				t.Fatal(err)
			}
			item, err = QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures, nil, due)
			if err != nil || item.ID == "" || item.Count != len(captures) {
				t.Fatalf("queue after removal: %#v, %v", item, err)
			}
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(f.ctx, due.Add(time.Second)); err != nil {
				t.Fatalf("scheduled release: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 3, "message_ownership": 3, "email_callback_jobs": 4, "scheduled_emails": 0})
		})
	}
}

func TestSharedSuppressionEnvelopesAndScope(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "local")
	due := time.Now().Add(time.Hour)
	for _, recipients := range [][]string{nil, {}, {"bad address"}} {
		capture := captures[0]
		capture.CallbackRecipients = recipients
		if err := StoreEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []EmailCapture{capture}, nil); err == nil {
			t.Fatalf("invalid capture envelope accepted: %#v", recipients)
		}
		if _, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []EmailCapture{capture}, nil, due); err == nil {
			t.Fatalf("invalid queue envelope accepted: %#v", recipients)
		}
	}
	if err := StoreEmailCapturesRejectingSuppressions(f.ctx, f.other, tokenID, captures, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("cross-environment capture: %v", err)
	}
	if _, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.other, tokenID, captures, nil, due); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("cross-environment queue: %v", err)
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, tokenID); err != nil {
		t.Fatal(err)
	}
	if err := StoreEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked capture revealed suppression or succeeded: %v", err)
	}
	if _, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures, nil, due); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked queue revealed suppression or succeeded: %v", err)
	}
	if err := StoreEmailCapturesRejectingSuppressions(context.Background(), f.env, "", captures, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("local capture accepted empty credential: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
}

func TestSharedSuppressionRollbackAndRecovery(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		t.Run(fmt.Sprint(scheduled), func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, "local")
			table := "mailbox"
			if scheduled {
				table = "scheduled_emails"
			}
			query := fmt.Sprintf(`CREATE TRIGGER revoke_shared AFTER INSERT ON %s BEGIN UPDATE %s SET Revoked=1 WHERE ID='%s'; END`, tenant(table), tenant("service_tokens"), tokenID)
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
			run := func() error {
				if scheduled {
					_, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures[:1], nil, time.Now().Add(time.Hour))
					return err
				}
				return StoreEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, captures[:1], nil)
			}
			if err := run(); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("mid-transaction revocation: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "mailbox_data": 0, "message_ownership": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
			if _, err := db.Exec(`DROP TRIGGER revoke_shared`); err != nil {
				t.Fatal(err)
			}
			if _, err := ActiveServiceToken(f.ctx, tokenID); err != nil {
				t.Fatalf("revocation escaped rollback: %v", err)
			}
			if err := run(); err != nil {
				t.Fatalf("retry after rollback: %v", err)
			}
		})
	}
}

func TestSharedSuppressionDoesNotChangeLegacyCaptureOrQueue(t *testing.T) {
	f, _, captures := sharedSuppressionFixture(t, "open")
	blocked := captures[1:2]
	ids, err := StoreEmailCapturesInEnvironment(f.ctx, f.env, blocked, nil)
	if err != nil || len(ids) != 1 {
		t.Fatalf("legacy capture changed: %v", err)
	}
	queued, err := QueueEmailCaptures(f.ctx, f.env, "", blocked, nil, time.Now().Add(time.Hour))
	if err != nil || queued.ID == "" {
		t.Fatalf("legacy queue changed: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 2, "scheduled_emails": 1})
}
