package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/lithammer/shortuuid/v4"
)

// QueueSimulatedEmailEvents atomically associates an explicit scenario with
// the capture and the existing callback activity and recovery queue.
func QueueSimulatedEmailEvents(ctx context.Context, environmentID, recordID, target string, message mailevents.Message) (string, error) {
	if environmentID == "" || recordID == "" || recordID == "latest" || !mailevents.ValidScenario(message.Scenario) {
		return "", errEmailCallbackInvalid
	}
	fingerprint, err := emailCallbackKeyFingerprint()
	if err != nil || config.EmailWebhookEventDelay < 0 {
		return "", ErrEmailCallbackUnavailable
	}
	events, err := mailevents.Prepare(message)
	if err != nil {
		return "", errEmailCallbackInvalid
	}
	job := EmailCallbackJob{
		ID: shortuuid.New(), RecordID: recordID, EnvironmentID: environmentID,
		CallbackURL: target, Recipient: message.Email, KeyFingerprint: fingerprint,
		Events: events, Delay: min(config.EmailWebhookEventDelay, 10*time.Second),
	}
	encoded, err := json.Marshal(events)
	if err != nil || len(encoded) > 65536 {
		return "", ErrEmailCallbackTooLarge
	}
	if !validEmailCallbackJob(&job) {
		return "", errEmailCallbackInvalid
	}
	err = withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		// Lock before checking ownership, as for incoming-email simulations.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_callback_jobs")+` WHERE 0`); err != nil {
			return err
		}
		query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s AS m WHERE m.ID = ? AND %s)`, tenant("mailbox"), ownershipPredicate("m.ID"))
		var owned bool
		if err := tx.QueryRowContext(ctx, query, recordID, "email", LegacyEnvironmentID, environmentID).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			return ErrRecordNotFound
		}
		return insertPreparedEmailCallbacks(ctx, tx, []preparedEmailCallback{{
			id: job.ID, recordID: recordID, environmentID: environmentID, target: target,
			recipient: message.Email, keyFingerprint: fingerprint, events: string(encoded), delay: job.Delay,
		}})
	})
	if err != nil {
		return "", err
	}
	scopedevents.Notify(environmentID)
	return job.ID, nil
}
