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

func TestSMTPSuppressionSingleCapture(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, mode)
			events, stop, err := scopedevents.SubscribeCaptures(f.env)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			for _, capture := range captures[1:] {
				id, err := StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, capture, nil)
				if id != "" || !errors.Is(err, ErrEmailRecipientSuppressed) {
					t.Fatalf("listed envelope was accepted: %q, %v", id, err)
				}
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "mailbox_data": 0, "message_ownership": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
			select {
			case <-events:
				t.Fatal("rejected SMTP capture emitted notification")
			default:
			}
			id, err := StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, captures[0], nil)
			if err != nil || id == "" {
				t.Fatalf("unlisted recipient rejected: %q, %v", id, err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 1})
			select {
			case event := <-events:
				if event.ID != id {
					t.Fatal("wrong accepted capture notification")
				}
			default:
				t.Fatal("accepted capture did not notify")
			}
		})
	}
}

func TestSMTPSuppressionGroupedTimedTransaction(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, mode)
			first := time.Now().UTC().Add(time.Hour).Truncate(time.Millisecond)
			last := first.Add(time.Hour)
			batch := []TimedEmailCapture{{Capture: captures[0]}, {Capture: captures[1], Due: first}, {Capture: captures[2], Due: last}}
			id, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, batch, nil)
			if id != "" || !errors.Is(err, ErrEmailRecipientSuppressed) {
				t.Fatalf("mixed transaction was accepted: %q, %v", id, err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "message_ownership": 0, "email_callback_jobs": 0, "email_callback_reports": 0, "scheduled_emails": 0})
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test", `"blind@tag"@example.test`}, true); err != nil {
				t.Fatal(err)
			}
			id, err = StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, batch, nil)
			if err != nil || id == "" {
				t.Fatalf("transaction did not recover: %q, %v", id, err)
			}
			items := requireSMTPQueue(t, f.env, 1, 2)
			if items[0].ID != id || !items[0].Due.Equal(first) {
				t.Fatalf("unexpected grouped queue identity: %#v", items[0])
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 1, "scheduled_emails": 1})
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(f.ctx, first); err != nil {
				t.Fatalf("first scheduled release: %v", err)
			}
			items = requireSMTPQueue(t, f.env, 1, 1)
			if items[0].ID != id || !items[0].Due.Equal(last) {
				t.Fatalf("group did not advance with its original ID: %#v", items[0])
			}
			if err := processScheduledEmails(f.ctx, last); err != nil {
				t.Fatalf("last scheduled release: %v", err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 3, "message_ownership": 3, "email_callback_jobs": 4, "scheduled_emails": 0})
		})
	}
}

func TestSMTPSuppressionTimedResultIdentity(t *testing.T) {
	for _, future := range []bool{false, true} {
		t.Run(fmt.Sprint(future), func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, "open")
			entry := TimedEmailCapture{Capture: captures[0]}
			if future {
				entry.Due = time.Now().Add(time.Hour)
			}
			id, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []TimedEmailCapture{entry}, nil)
			if err != nil || id == "" {
				t.Fatalf("timed acceptance: %q, %v", id, err)
			}
			if future {
				items := requireSMTPQueue(t, f.env, 1, 1)
				if items[0].ID != id {
					t.Fatal("future-only result did not identify queue item")
				}
			} else if found, err := RecordInEnvironment(f.ctx, "email", id, f.env); err != nil || !found {
				t.Fatalf("immediate-only result did not identify capture: %v", err)
			}
		})
	}
}

func TestSMTPSuppressionEnvelopesAndScope(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "local")
	for _, recipients := range [][]string{nil, {}, {"bad address"}} {
		capture := captures[0]
		capture.CallbackRecipients = recipients
		if _, err := StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, capture, nil); err == nil {
			t.Fatalf("invalid single envelope accepted: %#v", recipients)
		}
		if _, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []TimedEmailCapture{{Capture: capture, Due: time.Now().Add(time.Hour)}}, nil); err == nil {
			t.Fatalf("invalid timed envelope accepted: %#v", recipients)
		}
	}
	blocked := []TimedEmailCapture{{Capture: captures[1]}, {Capture: captures[0], Due: time.Now().Add(time.Hour)}}
	viewer, _, err := IssueServiceToken(f.ctx, f.env, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, credential := range []struct{ env, token string }{{f.other, tokenID}, {f.env, viewer.ID}, {f.env, ""}} {
		if _, err := StoreEmailCaptureRejectingSuppressions(f.ctx, credential.env, credential.token, captures[1], nil); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("invalid single scope: %v", err)
		}
		if _, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, credential.env, credential.token, blocked, nil); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("invalid timed scope: %v", err)
		}
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, tokenID); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, captures[1], nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked single capture revealed suppression: %v", err)
	}
	if _, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, blocked, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked timed capture revealed suppression: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
}

func TestSMTPSuppressionCallbackFailureAndRecovery(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "open")
	validPolicy := config.ScopedEmailCallbackPolicyFile
	config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "missing-policy.json")
	ctx, cancel := context.WithTimeout(f.ctx, 3*time.Second)
	defer cancel()
	if _, err := StoreEmailCaptureRejectingSuppressions(ctx, f.env, tokenID, captures[1], nil); !errors.Is(err, ErrEmailRecipientSuppressed) {
		t.Fatalf("bad callback policy hid suppression: %v", err)
	}
	blocked := []TimedEmailCapture{{Capture: captures[1], Due: time.Now().Add(time.Hour)}}
	if _, err := StoreSMTPTimedCapturesRejectingSuppressions(ctx, f.env, tokenID, blocked, nil); !errors.Is(err, ErrEmailRecipientSuppressed) {
		t.Fatalf("bad callback policy hid future-only suppression: %v", err)
	}
	if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMTPTimedCapturesRejectingSuppressions(ctx, f.env, tokenID, blocked, nil); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("accepted future-only request ignored bad callback policy: %v", err)
	}
	if _, err := StoreEmailCaptureRejectingSuppressions(ctx, f.env, tokenID, captures[0], nil); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("accepted single capture ignored bad callback policy: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
	config.ScopedEmailCallbackPolicyFile = validPolicy
	if id, err := StoreSMTPTimedCapturesRejectingSuppressions(ctx, f.env, tokenID, blocked, nil); err != nil || id == "" {
		t.Fatalf("future request did not recover: %q, %v", id, err)
	}
}

func TestSMTPSuppressionRevocationRollbackAndRecovery(t *testing.T) {
	for _, triggerTable := range []string{"mailbox", "scheduled_emails"} {
		t.Run(triggerTable, func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, "local")
			query := fmt.Sprintf(`CREATE TRIGGER revoke_smtp_suppression AFTER INSERT ON %s BEGIN UPDATE %s SET Revoked=1 WHERE ID='%s'; END`, tenant(triggerTable), tenant("service_tokens"), tokenID)
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
			batch := []TimedEmailCapture{{Capture: captures[0]}, {Capture: captures[0], Due: time.Now().Add(time.Hour)}}
			if id, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, batch, nil); id != "" || !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("revocation did not roll back SMTP transaction: %q, %v", id, err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "mailbox_data": 0, "message_ownership": 0, "email_callback_jobs": 0, "email_callback_reports": 0, "scheduled_emails": 0})
			if _, err := db.Exec(`DROP TRIGGER revoke_smtp_suppression`); err != nil {
				t.Fatal(err)
			}
			if _, err := ActiveServiceToken(f.ctx, tokenID); err != nil {
				t.Fatalf("revocation escaped rollback: %v", err)
			}
			if id, err := StoreSMTPTimedCapturesRejectingSuppressions(f.ctx, f.env, tokenID, batch, nil); err != nil || id == "" {
				t.Fatalf("retry after rollback: %q, %v", id, err)
			}
			requireSMTPQueue(t, f.env, 1, 1)
		})
	}
}

func TestSMTPSuppressionLeavesLegacyTimedPathUnchanged(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "open")
	batch := []TimedEmailCapture{{Capture: captures[1]}, {Capture: captures[1], Due: time.Now().Add(time.Hour)}}
	if id, err := StoreSMTPTimedCaptures(f.ctx, f.env, tokenID, batch, nil, false); err != nil || id == "" {
		t.Fatalf("existing SMTP timed path changed: %q, %v", id, err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "email_callback_jobs": 2, "scheduled_emails": 1})
}
