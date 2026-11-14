package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func clearSMSBody(ctx context.Context, executor recordExecer, predicate string, args []any, segments int) error {
	if segments < 1 {
		return errors.New("invalid segment count")
	}
	query := fmt.Sprintf(`UPDATE %s AS m SET Body = '', OriginalSegments = CASE WHEN OriginalSegments = 0 THEN ? ELSE OriginalSegments END WHERE %s`, tenant("sms_mailbox"), predicate)
	args = append([]any{segments}, args...)
	result, err := executor.ExecContext(ctx, query, args...)
	if err != nil {
		return preferContextError(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrRecordNotFound
	}
	return nil
}

func stopIncomingSMSCallbacks(ctx context.Context, tx *sql.Tx, id string) error {
	inbound := fmt.Sprintf(`EXISTS (SELECT 1 FROM %s WHERE ID = ? AND Direction = 'inbound')`, tenant("sms_mailbox"))
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE RecordID = ? AND `+inbound, tenant("sms_callback_jobs")), id, id); err != nil {
		return preferContextError(ctx, err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET State = 'stopped', Updated = ? WHERE RecordID = ? AND State IN ('pending', 'running') AND `+inbound, tenant("sms_callback_reports")), time.Now().UnixMilli(), id, id); err != nil {
		return preferContextError(ctx, err)
	}
	return nil
}

func notifySMSBodyCleared(environmentID, id string) {
	if environmentID == "" {
		broadcast("sms_update", struct{ ID, Body string }{ID: id, Body: ""})
		markDatabaseAction()
	} else {
		scopedevents.Notify(environmentID)
	}
}

// RedactTwilioSMS clears a client capture and rechecks its service token atomically.
func RedactTwilioSMS(ctx context.Context, token ServiceToken, account, id string, segments int) error {
	predicate, args := twilioSMSPredicate(token, account, id)
	if token.EnvironmentID == "" {
		if err := clearSMSBody(ctx, db, predicate, args, segments); err != nil {
			return err
		}
	} else {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := clearSMSBody(ctx, tx, predicate, args, segments); err != nil {
			return err
		}
		if err := stopIncomingSMSCallbacks(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return preferContextError(ctx, err)
		}
	}
	notifySMSBodyCleared(token.EnvironmentID, id)
	return nil
}

// RedactSMS clears a capture through the native interface, rechecking a scoped writer.
func RedactSMS(ctx context.Context, environmentID, id string, segments int) error {
	if id == "" || id == "latest" {
		return ErrRecordNotFound
	}
	predicate, args := `m.ID = ?`, []any{id}
	if environmentID == "" {
		if err := clearSMSBody(ctx, db, predicate, args, segments); err != nil {
			return err
		}
	} else {
		predicate += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "sms", LegacyEnvironmentID, environmentID)
		if err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
			if err := clearSMSBody(ctx, tx, predicate, args, segments); err != nil {
				return err
			}
			return stopIncomingSMSCallbacks(ctx, tx, id)
		}); err != nil {
			return err
		}
	}
	notifySMSBodyCleared(environmentID, id)
	return nil
}
