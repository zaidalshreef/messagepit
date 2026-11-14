package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// RedactTwilioSMS clears the body while retaining the original segment estimate.
// Pending inbound callbacks are removed in the same scoped SQLite transaction.
func RedactTwilioSMS(ctx context.Context, token ServiceToken, account, id string, segments int) error {
	if segments < 1 {
		return errors.New("invalid segment count")
	}
	predicate, args := twilioSMSPredicate(token, account, id)
	query := fmt.Sprintf(`UPDATE %s AS m SET Body = '', OriginalSegments = CASE WHEN OriginalSegments = 0 THEN ? ELSE OriginalSegments END WHERE %s`, tenant("sms_mailbox"), predicate)
	args = append([]any{segments}, args...)
	update := func(executor interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}) error {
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
	if token.EnvironmentID == "" {
		if err := update(db); err != nil {
			return err
		}
		broadcast("sms_update", struct{ ID, Body string }{ID: id, Body: ""})
		markDatabaseAction()
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := update(tx); err != nil {
		return err
	}
	inbound := fmt.Sprintf(`EXISTS (SELECT 1 FROM %s WHERE ID = ? AND Direction = 'inbound')`, tenant("sms_mailbox"))
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE RecordID = ? AND `+inbound, tenant("sms_callback_jobs")), id, id); err != nil {
		return preferContextError(ctx, err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET State = 'stopped', Updated = ? WHERE RecordID = ? AND State IN ('pending', 'running') AND `+inbound, tenant("sms_callback_reports")), time.Now().UnixMilli(), id, id); err != nil {
		return preferContextError(ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return preferContextError(ctx, err)
	}
	scopedevents.Notify(token.EnvironmentID)
	return nil
}
