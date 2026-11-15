package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/websession"
)

func recaptureFixture(t *testing.T, f clientLifecycleFixture) (string, []byte) {
	t.Helper()
	old := config.ScopedEmailCallbackPolicyFile
	config.ScopedEmailCallbackPolicyFile = ""
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = old })
	body := []byte("From: sender@example.test\r\nTo: original@example.test\r\nMessage-ID: <original@example.test>\r\nX-MessagePit-Correlation-ID: original-flow\r\nSubject: Synthetic\r\n\r\nOriginal synthetic body")
	yes := true
	capture := EmailCapture{
		Body: body, BlindCopies: []mail.Address{{Address: "blind@example.test", Name: "Blind"}}, EmailStream: "alerts",
		Source:          &EmailCaptureSource{Domain: "example.test", Recipients: []string{"original@example.test", "blind@example.test"}},
		CaptureMetadata: map[string]string{"synthetic": "value"}, Tags: []string{"sample-tag"},
		DeliverySecurity: &EmailDeliverySecurity{RequireTLS: &yes}, Tracking: &EmailTracking{Opens: &yes},
	}
	username := "mailgun"
	ids, err := StoreEmailCapturesInEnvironment(f.ctx, f.env, []EmailCapture{capture}, &username)
	if err != nil || len(ids) != 1 {
		t.Fatalf("source fixture: %v", err)
	}
	return ids[0], body
}

func TestRecaptureEmailPreservesSourceAndEnvelope(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			sourceID, body := recaptureFixture(t, f)
			updates, stopUpdates, err := scopedevents.Subscribe(f.env)
			if err != nil {
				t.Fatal(err)
			}
			defer stopUpdates()
			captures, stopCaptures, err := scopedevents.SubscribeCaptures(f.env)
			if err != nil {
				t.Fatal(err)
			}
			defer stopCaptures()
			recipients := []string{"new@example.test", "other@example.test"}
			copy, err := RecaptureEmail(f.ctx, f.env, sourceID, recipients, "", "")
			if err != nil || copy.ID == sourceID || copy.MessageID != "original@example.test" {
				t.Fatalf("generic copy: %#v, %v", copy, err)
			}
			raw, err := GetMessageRawContext(f.ctx, copy.ID)
			if err != nil || !bytes.Equal(raw, body) {
				t.Fatal("generic copy changed MIME")
			}
			meta, err := GetMetadata(copy.ID)
			if err != nil || !meta.LocalCopy || meta.EmailStream != "alerts" || meta.Source != nil || meta.Username != "" || !slices.Equal(meta.LocalCopyRecipients, recipients) || !meta.BccFromEnvelope || len(meta.Bcc) != 1 || meta.Bcc[0].Address != "blind@example.test" || meta.DeliverySecurity == nil || meta.DeliverySecurity.RequireTLS == nil || !*meta.DeliverySecurity.RequireTLS || meta.Tracking == nil || meta.CaptureMetadata["synthetic"] != "value" {
				t.Fatalf("generic copy metadata lost: %v", err)
			}
			item, err := ReadMessageContext(f.ctx, copy.ID)
			if err != nil || item.EmailStream != "alerts" || !slices.Equal(item.LocalCopyRecipients, recipients) || item.SourceDomain != "" || len(item.Bcc) != 1 {
				t.Fatalf("generic detail: %v", err)
			}
			tags, err := getMessageTags(f.ctx, db, copy.ID)
			if err != nil || !slices.Equal(tags, []string{"sample-tag"}) {
				t.Fatalf("copy tags: %v", err)
			}
			var links, jobs int
			if err := db.QueryRow(`SELECT COUNT(*) FROM capture_correlations WHERE RecordID=?`, copy.ID).Scan(&links); err != nil || links != 0 {
				t.Fatal("manual copy created an observation")
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE RecordID=?`, copy.ID).Scan(&jobs); err != nil || jobs != 0 {
				t.Fatal("manual copy queued callbacks")
			}
			select {
			case <-updates:
			default:
				t.Fatal("inbox refresh missing")
			}
			select {
			case <-captures:
				t.Fatal("manual copy emitted capture/push event")
			default:
			}
			provider, err := RecaptureEmail(f.ctx, f.env, sourceID, recipients, "mailgun", "example.test")
			if err != nil || provider.ID == sourceID || provider.ID == copy.ID || provider.MessageID != copy.MessageID {
				t.Fatalf("provider copy: %#v, %v", provider, err)
			}
			meta, err = GetMetadata(provider.ID)
			if err != nil || !meta.LocalCopy || meta.Username != "mailgun" || meta.Source == nil || meta.Source.Domain != "example.test" || !slices.Equal(meta.Source.Recipients, recipients) || meta.LocalCopyRecipients != nil {
				t.Fatal("provider copy provenance wrong")
			}
			item, err = ReadMessageContext(f.ctx, provider.ID)
			if err != nil || !slices.Equal(item.LocalCopyRecipients, recipients) || item.SourceDomain != "example.test" {
				t.Fatal("provider copy detail wrong")
			}
			if matches, err := EmailSourceMatches(f.ctx, f.env, "mailgun", "example.test", provider.ID); err != nil || !matches {
				t.Fatal("provider copy unavailable by own key")
			}
			repeated, err := RecaptureEmail(f.ctx, f.env, sourceID, recipients, "mailgun", "example.test")
			if err != nil || repeated.ID == provider.ID || repeated.MessageID != provider.MessageID {
				t.Fatal("retry did not create a separate copy")
			}
		})
	}
}

func TestRecaptureEmailValidationAndStandalone(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	sourceID, body := recaptureFixture(t, f)
	for _, recipients := range [][]string{nil, {"bad"}, {"one@example.test", "one@EXAMPLE.TEST"}, {"Name <one@example.test>"}} {
		if _, err := RecaptureEmail(f.ctx, f.env, sourceID, recipients, "", ""); !errors.Is(err, ErrInvalidEmailRecapture) {
			t.Fatalf("invalid envelope: %v", err)
		}
	}
	if _, err := RecaptureEmail(f.ctx, f.env, "latest", []string{"new@example.test"}, "", ""); !errors.Is(err, ErrInvalidEmailRecapture) {
		t.Fatal("latest accepted")
	}
	if _, err := RecaptureEmail(f.ctx, f.other, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("cross environment copy: %v", err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "mailgun", "other.test"); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("cross domain copy: %v", err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "other", "example.test"); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("cross adapter copy: %v", err)
	}
	if _, err := RecaptureEmail(f.ctx, "", sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatal("workspace allowed unscoped copy")
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := RecaptureEmail(ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	oldDriver := sqlDriver
	sqlDriver = "rqlite"
	_, unsupportedErr := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", "")
	sqlDriver = oldDriver
	if !errors.Is(unsupportedErr, ErrEmailRecaptureUnavailable) {
		t.Fatalf("rqlite boundary: %v", unsupportedErr)
	}
	config.OpenWorkspace, config.LocalAuth = false, false
	username := "mailgun"
	standalone, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"original@example.test"}}}, &username)
	if err != nil {
		t.Fatal(err)
	}
	previousWebhook := WebhookFunc
	webhookCalled := false
	WebhookFunc = func(any) { webhookCalled = true }
	defer func() { WebhookFunc = previousWebhook }()
	copy, err := RecaptureEmail(context.Background(), "", standalone, []string{"new@example.test"}, "mailgun", "example.test")
	if err != nil || copy.ID == standalone {
		t.Fatalf("standalone copy: %v", err)
	}
	if webhookCalled {
		t.Fatal("standalone copy invoked the legacy webhook")
	}
	raw, err := GetMessageRaw(copy.ID)
	if err != nil || !bytes.Equal(raw, body) {
		t.Fatal("standalone MIME changed")
	}
	meta, err := GetMetadata(copy.ID)
	if err != nil || meta.Source == nil || !meta.LocalCopy || !slices.Equal(meta.Source.Recipients, []string{"new@example.test"}) {
		t.Fatal("standalone envelope missing")
	}
}

func TestRecaptureEmailSnapshotChangeAndRecovery(t *testing.T) {
	for _, change := range []string{"delete", "move", "body", "metadata", "tags"} {
		t.Run(change, func(t *testing.T) {
			f := newClientLifecycleFixture(t, "open")
			sourceID, _ := recaptureFixture(t, f)
			snapshot, err := readEmailRecaptureSnapshot(f.ctx, db, f.env, sourceID, "", "")
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := prepareLocalEmailCopy(f.ctx, f.env, snapshot, []string{"new@example.test"}, "", "")
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "delete":
				err = DeleteEnvironmentRecord(f.ctx, "email", sourceID, f.env)
			case "move":
				_, err = db.Exec(`UPDATE message_ownership SET EnvironmentID=? WHERE Kind='email' AND RecordID=?`, f.other, sourceID)
			case "body":
				_, err = db.Exec(`UPDATE mailbox_data SET Email=Email || 'x' WHERE ID=?`, sourceID)
			case "metadata":
				_, err = db.Exec(`UPDATE mailbox SET Metadata=json_set(Metadata, '$.CaptureMetadata.synthetic', 'changed') WHERE ID=?`, sourceID)
			case "tags":
				_, err = SetMessageTags(sourceID, []string{"different-tag"})
			}
			if err != nil {
				t.Fatal(err)
			}
			err = commitEmailRecapture(f.ctx, f.env, sourceID, "", "", snapshot, prepared, nil)
			if change == "delete" || change == "move" {
				if !errors.Is(err, ErrRecordNotFound) {
					t.Fatalf("missing source: %v", err)
				}
			} else if !errors.Is(err, ErrEmailRecaptureChanged) {
				t.Fatalf("changed source: %v", err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox WHERE ID=?`, prepared.id).Scan(&count); err != nil || count != 0 {
				t.Fatal("stale copy committed")
			}
		})
	}
}

func TestRecaptureEmailRollbackAndRevocation(t *testing.T) {
	f := newClientLifecycleFixture(t, "local")
	sourceID, _ := recaptureFixture(t, f)
	trigger := fmt.Sprintf(`CREATE TRIGGER block_local_copy BEFORE INSERT ON mailbox WHEN NEW.ID != '%s' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, sourceID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); err == nil {
		t.Fatal("write failure accepted")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&count); err != nil || count != 1 {
		t.Fatal("write failure left partial copy")
	}
	if _, err := db.Exec(`DROP TRIGGER block_local_copy`); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER revoke_local_copy AFTER INSERT ON mailbox WHEN NEW.ID != '%s' BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, sourceID, f.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("in-flight revocation: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&count); err != nil || count != 1 {
		t.Fatal("revoked copy committed")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_local_copy`); err != nil {
		t.Fatal(err)
	}
	snapshot, err := readEmailRecaptureSnapshot(f.ctx, db, f.env, sourceID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := prepareLocalEmailCopy(f.ctx, f.env, snapshot, []string{"new@example.test"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := RevokeServiceToken(context.Background(), f.env, f.token.ID); err != nil {
		t.Fatal(err)
	}
	if err := commitEmailRecapture(f.ctx, f.env, sourceID, "", "", snapshot, prepared, nil); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revocation between snapshot and commit: %v", err)
	}
	if err := commitEmailRecapture(f.ctx, f.env, sourceID, "", "", snapshot, nil, ErrRecordNotFound); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked writer learned missing source: %v", err)
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=0 WHERE ID=?`, f.token.ID); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER delete_copy_source AFTER INSERT ON mailbox WHEN NEW.ID != '%s' BEGIN DELETE FROM mailbox WHERE ID='%s'; END`, sourceID, sourceID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("in-flight source deletion: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&count); err != nil || count != 1 {
		t.Fatal("source deletion/copy was not rolled back")
	}
	if _, err := db.Exec(`DROP TRIGGER delete_copy_source`); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); err != nil {
		t.Fatalf("copy did not recover: %v", err)
	}
}

func TestRecaptureEmailLocalUserRevocation(t *testing.T) {
	f := newClientLifecycleFixture(t, "local")
	sourceID, _ := recaptureFixture(t, f)
	ctx := context.Background()
	if err := CreateLocalUser(ctx, "synthetic-user", "synthetic-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO project_memberships (ProjectID,Issuer,Subject,Role) SELECT ProjectID,?,?,? FROM project_environments WHERE ID=?`, websession.LocalIssuer, "synthetic-user", "developer", f.env); err != nil {
		t.Fatal(err)
	}
	principal, err := AuthenticateLocalUser(ctx, "synthetic-user", "synthetic-password")
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithPrincipal(ctx, principal)
	trigger := fmt.Sprintf(`CREATE TRIGGER disable_copy_user AFTER INSERT ON mailbox WHEN NEW.ID != '%s' BEGIN UPDATE local_users SET Disabled=1 WHERE Username='synthetic-user'; END`, sourceID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(actor, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("disabled user: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER disable_copy_user`); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER demote_copy_user AFTER INSERT ON mailbox WHEN NEW.ID != '%s' BEGIN UPDATE project_memberships SET Role='viewer' WHERE Subject='synthetic-user'; END`, sourceID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(actor, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("demoted user: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER demote_copy_user`); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(actor, f.env, sourceID, []string{"new@example.test"}, "", ""); err != nil {
		t.Fatalf("local user recovery: %v", err)
	}
}

func TestRecaptureEmailCorruptSourceAndRecovery(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	sourceID, _ := recaptureFixture(t, f)
	var metadata string
	var originalSize int64
	if err := db.QueryRow(`SELECT Metadata, Size FROM mailbox WHERE ID=?`, sourceID).Scan(&metadata, &originalSize); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata='invalid json' WHERE ID=?`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatalf("corrupt source: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata=? WHERE ID=?`, metadata, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET MessageID='different@example.test' WHERE ID=?`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatalf("mismatched source Message-ID: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET MessageID='original@example.test' WHERE ID=?`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Size=? WHERE ID=?`, MaxEmailBatchBytes+1, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); !errors.Is(err, ErrEmailBatchTooLarge) {
		t.Fatalf("oversized source: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Size=? WHERE ID=?`, originalSize, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", ""); err != nil {
		t.Fatalf("source recovery: %v", err)
	}
}

func TestRecaptureEmailMetadataInvariant(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	sourceID, _ := recaptureFixture(t, f)
	copy, err := RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "mailgun", "example.test")
	if err != nil {
		t.Fatal(err)
	}
	var original string
	if err := db.QueryRow(`SELECT Metadata FROM mailbox WHERE ID=?`, copy.ID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata=json_set(Metadata, '$.LocalCopyRecipients', json('["duplicate@example.test"]')) WHERE ID=?`, copy.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMessageContext(f.ctx, copy.ID); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatalf("ambiguous copy envelope shown: %v", err)
	}
	if _, err := ReadEmailCaptureSource(f.ctx, f.env, "mailgun", "example.test", copy.ID); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatalf("ambiguous provider source accepted: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata=? WHERE ID=?`, original, copy.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata=json_set(json_remove(Metadata, '$.DeliverySecurity'), '$.DeliverySecurityUnavailable', json('true')) WHERE ID=?`, sourceID); err != nil {
		t.Fatal(err)
	}
	copy, err = RecaptureEmail(f.ctx, f.env, sourceID, []string{"new@example.test"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := GetMetadata(copy.ID)
	if err != nil || !metadata.DeliverySecurityUnavailable || metadata.DeliverySecurity != nil {
		t.Fatal("copy lost unavailable delivery-security flag")
	}
}
