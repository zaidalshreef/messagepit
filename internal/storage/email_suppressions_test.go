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

func TestEmailSuppressionsLifecycleAndIsolation(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			empty, err := ListEmailSuppressions(f.ctx, f.env)
			if err != nil || empty == nil || len(empty) != 0 {
				t.Fatalf("empty list: %#v, %v", empty, err)
			}
			inputs := []string{"User@EXAMPLE.test", "User@example.test", "user@example.test", `"user@tag"@example.test`, "bad address"}
			changes, err := ChangeEmailSuppressions(f.ctx, f.env, inputs, false)
			if err != nil || len(changes) != len(inputs) || !changes[0].Valid || !changes[1].Valid || !changes[2].Valid || !changes[3].Valid || changes[4].Valid {
				t.Fatalf("changes: %#v, %v", changes, err)
			}
			items, err := ListEmailSuppressions(f.ctx, f.env)
			if err != nil || len(items) != 3 {
				t.Fatalf("normalized suppressions: %#v, %v", items, err)
			}
			for _, item := range items {
				if item.CreatedAt.IsZero() || item.CreatedAt.After(time.Now().Add(time.Second)) {
					t.Fatalf("bad creation time: %#v", item)
				}
			}
			other, err := ListEmailSuppressions(f.ctx, f.other)
			if err != nil || len(other) != 0 {
				t.Fatalf("other environment inherited suppressions: %#v, %v", other, err)
			}
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"User@example.test", "missing@example.test"}, true); err != nil {
				t.Fatal(err)
			}
			items, err = ListEmailSuppressions(f.ctx, f.env)
			if err != nil || len(items) != 2 {
				t.Fatalf("idempotent remove: %#v, %v", items, err)
			}
			if mode == "local" {
				if _, err := ChangeEmailSuppressions(f.ctx, f.other, nil, false); !errors.Is(err, ErrEnvironmentNotFound) {
					t.Fatalf("cross-environment no-op write: %v", err)
				}
				if _, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, f.token.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"bad address"}, false); !errors.Is(err, ErrEnvironmentNotFound) {
					t.Fatalf("revoked invalid-only write: %v", err)
				}
			}
			if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, f.env); err != nil {
				t.Fatal(err)
			}
			var remaining int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_suppressions WHERE EnvironmentID=?`, f.env).Scan(&remaining); err != nil || remaining != 0 {
				t.Fatalf("environment deletion cleanup: %d, %v", remaining, err)
			}
		})
	}
}

func TestEmailSuppressionCaptureMixedBatchAndCallbacks(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test", `"blind@tag"@example.test`}, false); err != nil {
				t.Fatal(err)
			}
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			path := filepath.Join(t.TempDir(), "email-policy.json")
			policy := fmt.Sprintf(`{"targets":[{"environment_id":%q,"url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`, f.env)
			if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
				t.Fatal(err)
			}
			config.ScopedEmailCallbackPolicyFile = path
			events, stop, err := scopedevents.SubscribeCaptures(f.env)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			body := []byte("From: sender@example.test\r\nTo: good@example.test\r\nSubject: Synthetic\r\n\r\nBody")
			captures := []EmailCapture{
				{Body: body, CallbackRecipients: []string{"good@example.test"}},
				{Body: body, CallbackRecipients: []string{"good@example.test", "blocked@EXAMPLE.test"}},
				{Body: body, CallbackRecipients: []string{"good@example.test", `"blind@tag"@EXAMPLE.test`}},
			}
			var results []EmailCaptureSuppressionResult
			if mode == "open" {
				results, err = StoreEmailCapturesInEnvironmentWithSuppressions(f.ctx, f.env, captures, nil)
			} else {
				results, err = StoreServiceEmailCapturesWithSuppressions(f.ctx, f.token, captures, nil)
			}
			if err != nil || len(results) != 3 || results[0].ID == "" || results[0].Suppressed || results[1].ID != "" || !results[1].Suppressed || results[2].ID != "" || !results[2].Suppressed {
				t.Fatalf("mixed batch: %#v, %v", results, err)
			}
			for table, want := range map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 1} {
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != want {
					t.Fatalf("%s count %d, wanted %d: %v", table, count, want, err)
				}
			}
			select {
			case event := <-events:
				if event.ID != results[0].ID {
					t.Fatal("wrong capture notification")
				}
			default:
				t.Fatal("accepted capture did not notify")
			}
			select {
			case <-events:
				t.Fatal("suppressed capture notified")
			default:
			}
			// An unusable callback policy does not turn a rejected message into a
			// callback failure, and the database connection remains available.
			config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "missing.json")
			ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
			defer cancel()
			if mode == "open" {
				results, err = StoreEmailCapturesInEnvironmentWithSuppressions(ctx, f.env, captures[1:2], nil)
			} else {
				results, err = StoreServiceEmailCapturesWithSuppressions(ctx, f.token, captures[1:2], nil)
			}
			if err != nil || len(results) != 1 || !results[0].Suppressed {
				t.Fatalf("suppressed-only batch: %#v, %v", results, err)
			}
		})
	}
}

func TestSuppressionCaptureRechecksServiceAndEnvironment(t *testing.T) {
	f := newClientLifecycleFixture(t, "local")
	if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, false); err != nil {
		t.Fatal(err)
	}
	capture := EmailCapture{Body: []byte("From: a@example.test\r\nTo: blocked@example.test\r\n\r\nBody"), CallbackRecipients: []string{"blocked@example.test"}}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, f.token.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreServiceEmailCapturesWithSuppressions(f.ctx, f.token, []EmailCapture{capture}, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("suppressed batch accepted revoked credential: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM project_environments WHERE ID=?`, f.env); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreEmailCapturesInEnvironmentWithSuppressions(context.Background(), f.env, []EmailCapture{capture}, nil); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("deleted environment accepted: %v", err)
	}
}

func TestSuppressionCaptureRejectsMissingEnvelopeAndRollsBackRevocation(t *testing.T) {
	f := newClientLifecycleFixture(t, "local")
	body := []byte("From: a@example.test\r\nTo: good@example.test\r\n\r\nBody")
	for _, recipients := range [][]string{nil, {}, {"bad address"}} {
		capture := EmailCapture{Body: body, CallbackRecipients: recipients}
		if _, err := StoreServiceEmailCapturesWithSuppressions(f.ctx, f.token, []EmailCapture{capture}, nil); err == nil {
			t.Fatalf("invalid envelope accepted: %#v", recipients)
		}
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER suppression_revoke AFTER INSERT ON %s BEGIN UPDATE %s SET Revoked=1 WHERE ID='%s'; END`, tenant("mailbox"), tenant("service_tokens"), f.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	capture := EmailCapture{Body: body, CallbackRecipients: []string{"good@example.test"}}
	if _, err := StoreServiceEmailCapturesWithSuppressions(f.ctx, f.token, []EmailCapture{capture}, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("capture ignored mid-transaction revocation: %v", err)
	}
	for _, table := range []string{"mailbox", "mailbox_data", "message_ownership", "email_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("revoked capture left %s rows: %d, %v", table, count, err)
		}
	}
	if _, err := ActiveServiceToken(f.ctx, f.token.ID); err != nil {
		t.Fatalf("revocation should have rolled back: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER suppression_revoke`); err != nil {
		t.Fatal(err)
	}
	results, err := StoreServiceEmailCapturesWithSuppressions(f.ctx, f.token, []EmailCapture{capture}, nil)
	if err != nil || len(results) != 1 || results[0].ID == "" || results[0].Suppressed {
		t.Fatalf("retry after rollback: %#v, %v", results, err)
	}
}

func TestEmailSuppressionCapacityRollsBackBatch(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxEmailSuppressionsPerEnvironment-1; i++ {
		email := fmt.Sprintf("fixture-%d@example.test", i)
		if _, err := tx.Exec(`INSERT INTO email_suppressions (EnvironmentID, AddressKey, Email, Created) VALUES (?, ?, ?, ?)`, f.env, email, email, time.Now().UnixMilli()); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"first-new@example.test", "second-new@example.test"}, false); !errors.Is(err, ErrEmailSuppressionLimit) {
		t.Fatalf("capacity not enforced: %v", err)
	}
	var count, unexpected int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN AddressKey IN ('first-new@example.test', 'second-new@example.test') THEN 1 END) FROM email_suppressions WHERE EnvironmentID = ?`, f.env).Scan(&count, &unexpected); err != nil || count != MaxEmailSuppressionsPerEnvironment-1 || unexpected != 0 {
		t.Fatalf("capacity failure partially committed: total %d, unexpected %d, %v", count, unexpected, err)
	}
}
