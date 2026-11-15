package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteSMTPBatchControls(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMTP_BATCH_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace, config.MaxMessages = false, false, 0
	setup("smtp_batch_controls_rqlite")
	defer Close()
	ctx := context.Background()
	if err := DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"scheduled_emails", "scheduled_email_batches"} {
		if _, err := db.Exec(`DELETE FROM ` + tenant(table)); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := CreateScheduledEmailBatch(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	last := first.Add(time.Hour)
	inputs := []TimedEmailCapture{smtpTimedCapture("immediate", "rqlite-mixed-batch", time.Time{}), smtpTimedCapture("first", "rqlite-mixed-batch", first), smtpTimedCapture("last", "rqlite-mixed-batch", last)}
	if id, err := StoreSMTPTimedCapturesInBatch(ctx, "", "", batch.ID, inputs, nil, true, false); err != nil || id == "" || CountTotal() != 1 {
		t.Fatalf("mixed enqueue failed: %v", err)
	}
	if err := CreateScheduledEmailBatchControl(ctx, "", "", batch.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, first); err != nil || CountTotal() != 1 {
		t.Fatalf("paused work released: %v", err)
	}
	if err := DeleteScheduledEmailBatchControl(ctx, "", "", batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, first); err != nil || CountTotal() != 2 {
		t.Fatalf("first capture failed: %v", err)
	}
	if err := processScheduledEmails(ctx, last); err != nil || CountTotal() != 3 {
		t.Fatalf("later capture was lost: %v", err)
	}
	requireSMTPQueue(t, "", 0, 0)
	if id, err := StoreSMTPTimedCapturesInBatch(ctx, "", "", batch.ID, inputs, nil, true, false); err != nil || id != "" || CountTotal() != 3 {
		t.Fatalf("duplicate mixed transaction: id=%q err=%v", id, err)
	}

	for _, status := range []string{"cancel", "pause"} {
		controlled, err := CreateScheduledEmailBatch(ctx, "", "")
		if err != nil {
			t.Fatal(err)
		}
		items := []TimedEmailCapture{smtpTimedCapture("first", "rqlite-"+status, first), smtpTimedCapture("last", "rqlite-"+status, last)}
		id, err := StoreSMTPTimedCapturesInBatch(ctx, "", "", controlled.ID, items, nil, true, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := CreateScheduledEmailBatchControl(ctx, "", "", controlled.ID, status); err != nil {
			t.Fatal(err)
		}
		var encoded string
		if err := db.QueryRow(`SELECT Payload FROM `+tenant("scheduled_emails")+` WHERE ID = ?`, id).Scan(&encoded); err != nil {
			t.Fatal(err)
		}
		var payload scheduledPayload
		if err := json.Unmarshal([]byte(encoded), &payload); err != nil {
			t.Fatal(err)
		}
		oldDue := time.Now().Add(-time.Hour).UnixMilli()
		if status == "pause" {
			oldDue = time.Now().Add(-scheduledEmailPauseExpiry - time.Hour).UnixMilli()
		}
		payload.Batch.SMTPTimed.Items[0].Due = oldDue
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE `+tenant("scheduled_emails")+` SET Due = ?, Payload = ?, Size = ? WHERE ID = ?`, oldDue, string(data), len(data), id); err != nil {
			t.Fatal(err)
		}
		if status == "cancel" {
			trigger := fmt.Sprintf(`CREATE TRIGGER reject_smtp_batch_trim BEFORE UPDATE ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("scheduled_emails"))
			if _, err := db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			if err := DeleteScheduledEmailBatchControl(ctx, "", "", controlled.ID); err == nil {
				t.Fatal("failed trim cleared the control")
			}
			if state, err := ReadScheduledEmailBatch(ctx, "", "", controlled.ID); err != nil || state.Status != status {
				t.Fatal("failed trim changed the control")
			}
			var after string
			if err := db.QueryRow(`SELECT Payload FROM `+tenant("scheduled_emails")+` WHERE ID = ?`, id).Scan(&after); err != nil || after != string(data) {
				t.Fatal("failed trim changed the payload")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_smtp_batch_trim`); err != nil {
				t.Fatal(err)
			}
		}
		if err := DeleteScheduledEmailBatchControl(ctx, "", "", controlled.ID); err != nil {
			t.Fatal(err)
		}
		if queued := requireSMTPQueue(t, "", 1, 1); !queued[0].Due.Equal(last) {
			t.Fatal("clear discarded the later rqlite recipient")
		}
		before := CountTotal()
		if err := processScheduledEmails(ctx, last); err != nil || CountTotal() != before+1 {
			t.Fatalf("later rqlite recipient did not release: %v", err)
		}
		requireSMTPQueue(t, "", 0, 0)
	}
	t.Run("cutoff_after_discard", assertSMTPBatchCutoffAfterDiscard)
}
