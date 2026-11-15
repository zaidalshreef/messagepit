package storage

import (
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

func TestTimedEmailSuppressionRejectsMixedRequest(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, mode)
			due := time.Now().UTC().Add(time.Hour).Truncate(time.Millisecond)
			timed := []TimedEmailCapture{
				{Capture: captures[0]},
				{Capture: captures[1], Due: due},
				{Capture: captures[2], Due: due.Add(time.Hour)},
			}
			events, stop, err := scopedevents.SubscribeCaptures(f.env)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, timed, nil); !errors.Is(err, ErrEmailRecipientSuppressed) {
				t.Fatalf("mixed request was not rejected: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "mailbox_data": 0, "message_ownership": 0, "email_callback_jobs": 0, "email_callback_reports": 0, "scheduled_emails": 0})
			select {
			case <-events:
				t.Fatal("rejected request emitted a capture notification")
			default:
			}
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test", `"blind@tag"@example.test`}, true); err != nil {
				t.Fatal(err)
			}
			if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, timed, nil); err != nil {
				t.Fatalf("recovery after removal: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 1, "scheduled_emails": 2})
			// The list may change after acceptance without changing scheduled work.
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(f.ctx, due.Add(time.Hour+time.Second)); err != nil {
				t.Fatalf("release accepted work: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 3, "message_ownership": 3, "email_callback_jobs": 4, "scheduled_emails": 0})
		})
	}
}

func TestTimedEmailSuppressionCallbackFailureAndRecovery(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "open")
	validPolicy := config.ScopedEmailCallbackPolicyFile
	config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "missing-policy.json")
	timed := []TimedEmailCapture{{Capture: captures[0]}, {Capture: captures[1], Due: time.Now().Add(time.Hour)}}
	ctx, cancel := context.WithTimeout(f.ctx, 3*time.Second)
	defer cancel()
	if err := StoreTimedEmailCapturesRejectingSuppressions(ctx, f.env, tokenID, timed, nil); !errors.Is(err, ErrEmailRecipientSuppressed) {
		t.Fatalf("bad callback configuration hid suppression: %v", err)
	}
	futureOnly := []TimedEmailCapture{{Capture: captures[1], Due: time.Now().Add(time.Hour)}}
	if err := StoreTimedEmailCapturesRejectingSuppressions(ctx, f.env, tokenID, futureOnly, nil); !errors.Is(err, ErrEmailRecipientSuppressed) {
		t.Fatalf("bad callback configuration hid future-only suppression: %v", err)
	}
	if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, true); err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesRejectingSuppressions(ctx, f.env, tokenID, timed, nil); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("bad callback configuration was ignored after acceptance: %v", err)
	}
	if err := StoreTimedEmailCapturesRejectingSuppressions(ctx, f.env, tokenID, futureOnly, nil); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("future-only request ignored bad callback configuration: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "message_ownership": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
	config.ScopedEmailCallbackPolicyFile = validPolicy
	if err := StoreTimedEmailCapturesRejectingSuppressions(ctx, f.env, tokenID, timed, nil); err != nil {
		t.Fatalf("retry after callback recovery: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 1, "scheduled_emails": 1})
}

func TestTimedEmailSuppressionEnvelopeAndScope(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "local")
	for _, recipients := range [][]string{nil, {}, {"bad address"}} {
		for _, due := range []time.Time{{}, time.Now().Add(time.Hour)} {
			capture := captures[0]
			capture.CallbackRecipients = recipients
			if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []TimedEmailCapture{{Capture: capture, Due: due}}, nil); err == nil {
				t.Fatalf("invalid envelope accepted: %#v", recipients)
			}
		}
	}
	timed := []TimedEmailCapture{{Capture: captures[1]}, {Capture: captures[0], Due: time.Now().Add(time.Hour)}}
	if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.other, tokenID, timed, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("cross-environment request: %v", err)
	}
	other, _, err := IssueServiceToken(f.ctx, f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.other, other.ID, timed, nil); err != nil {
		t.Fatalf("other environment inherited suppression: %v", err)
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, tokenID); err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, timed, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked token learned suppression result: %v", err)
	}
	if err := StoreTimedEmailCapturesRejectingSuppressions(context.Background(), f.env, "", timed, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("local request accepted empty token: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM message_ownership WHERE EnvironmentID=?`, f.env).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected request created %d records: %v", count, err)
	}
}

func TestTimedEmailSuppressionRevocationRollsBackAndRecovers(t *testing.T) {
	for _, triggerTable := range []string{"mailbox", "scheduled_emails"} {
		t.Run(triggerTable, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, "local")
			query := fmt.Sprintf(`CREATE TRIGGER revoke_timed AFTER INSERT ON %s BEGIN UPDATE %s SET Revoked=1 WHERE ID='%s'; END`, tenant(triggerTable), tenant("service_tokens"), tokenID)
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
			timed := []TimedEmailCapture{{Capture: captures[0]}, {Capture: captures[0], Due: time.Now().Add(time.Hour)}}
			if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, timed, nil); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("mid-transaction revocation: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "mailbox_data": 0, "message_ownership": 0, "email_callback_jobs": 0, "email_callback_reports": 0, "scheduled_emails": 0})
			if _, err := db.Exec(`DROP TRIGGER revoke_timed`); err != nil {
				t.Fatal(err)
			}
			if _, err := ActiveServiceToken(f.ctx, tokenID); err != nil {
				t.Fatalf("revocation escaped rollback: %v", err)
			}
			if err := StoreTimedEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, timed, nil); err != nil {
				t.Fatalf("retry after rollback: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 1, "scheduled_emails": 1})
		})
	}
}

func TestTimedEmailSuppressionLeavesExistingTimedPathUnchanged(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "open")
	timed := []TimedEmailCapture{{Capture: captures[1]}, {Capture: captures[1], Due: time.Now().Add(time.Hour)}}
	if err := StoreTimedEmailCaptures(f.ctx, f.env, tokenID, timed, nil); err != nil {
		t.Fatalf("existing timed capture changed: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 2, "scheduled_emails": 1})
}
