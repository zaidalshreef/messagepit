package storage

import (
	"context"
	"errors"
	"time"

	"github.com/rqlite/gorqlite"
)

// The guard and all captures run in the same rqlite transaction. A concurrent
// cancellation or another worker makes the guard fail before any insert.
func releaseRqliteScheduledEmail(ctx context.Context, id, environmentID, batchID string, now time.Time, prepared []*preparedEmail, ignoreExistingMessageID bool) (bool, error) {
	if environmentID != "" {
		return false, ErrEnvironmentNotFound
	}
	queue := tenant("scheduled_emails")
	active := `BatchID = ? AND (BatchID = '' OR EXISTS (SELECT 1 FROM ` + tenant("scheduled_email_batches") + ` AS b WHERE b.ID = ` + queue + `.BatchID AND b.EnvironmentID = ` + queue + `.EnvironmentID AND ` + scheduledBatchIntegritySQL("b") + ` AND b.Status = ''))`
	statements := []gorqlite.ParameterizedStatement{
		{Query: `UPDATE ` + queue + ` SET RetryAfter = RetryAfter WHERE ID = ? AND EnvironmentID = ? AND Due <= ? AND RetryAfter <= ? AND ` + active, Arguments: []any{id, environmentID, now.UnixMilli(), now.UnixMilli(), batchID}},
		{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled email no longer pending') END`},
	}
	if ignoreExistingMessageID {
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     `SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM ` + tenant("mailbox") + ` WHERE MessageID = ?) THEN 1 ELSE json('duplicate scheduled email') END`,
			Arguments: []any{prepared[0].messageID},
		})
	}
	insertTag, insertLink := capturedEmailTagSQL("")
	for _, item := range prepared {
		statements = append(statements,
			gorqlite.ParameterizedStatement{Query: item.summarySQL, Arguments: item.summaryArgs},
			gorqlite.ParameterizedStatement{Query: item.dataSQL, Arguments: item.dataArgs},
		)
		for _, tag := range item.tags {
			statements = append(statements,
				gorqlite.ParameterizedStatement{Query: insertTag, Arguments: []any{tag, ""}},
				gorqlite.ParameterizedStatement{Query: insertLink, Arguments: []any{item.id, "", tag}},
			)
		}
	}
	deleteIndex := len(statements)
	statements = append(statements,
		gorqlite.ParameterizedStatement{Query: `DELETE FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ? AND ` + active, Arguments: []any{id, environmentID, batchID}},
		gorqlite.ParameterizedStatement{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled email no longer pending') END`},
	)
	stateGuard := -1
	if batchID != "" {
		stateGuard = len(statements)
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     `SELECT CASE WHEN EXISTS(SELECT 1 FROM ` + tenant("scheduled_email_batches") + ` WHERE ID = ? AND EnvironmentID = ? AND ` + scheduledBatchIntegritySQL("") + ` AND Status = '') THEN 1 ELSE json('scheduled email batch changed') END`,
			Arguments: []any{batchID, environmentID},
		})
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		checkPending := len(results) > 1 && results[1].Err != nil || len(results) > deleteIndex+1 && results[deleteIndex+1].Err != nil || stateGuard >= 0 && len(results) > stateGuard && results[stateGuard].Err != nil
		if ignoreExistingMessageID && len(results) > 2 && results[2].Err != nil {
			// Delete only while the duplicate still exists. If it disappeared, leave
			// the item queued for retry rather than losing an eligible capture.
			query := `DELETE FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ? AND ` + active + ` AND EXISTS(SELECT 1 FROM ` + tenant("mailbox") + ` WHERE MessageID = ?)`
			result, deleteErr := db.ExecContext(ctx, query, id, environmentID, batchID, prepared[0].messageID)
			if deleteErr != nil {
				return false, deleteErr
			}
			count, deleteErr := result.RowsAffected()
			if deleteErr != nil {
				return false, deleteErr
			}
			if count == 1 {
				return false, nil
			}
			if count != 0 {
				return false, errors.New("invalid scheduled email storage response")
			}
			checkPending = true
		}
		if checkPending {
			var pending float64 // rqlite represents numeric results as float64.
			query := `SELECT EXISTS(SELECT 1 FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ? AND Due <= ? AND RetryAfter <= ? AND ` + active + `)`
			if queryErr := db.QueryRowContext(ctx, query, id, environmentID, now.UnixMilli(), now.UnixMilli(), batchID).Scan(&pending); queryErr != nil {
				return false, queryErr
			}
			if pending == 0 {
				return false, nil
			}
			if pending != 1 {
				return false, errors.New("invalid scheduled email storage response")
			}
		}
		return false, err
	}
	if len(results) != len(statements) || results[0].Write == nil || results[0].Write.RowsAffected != 1 || results[1].Query == nil || results[deleteIndex].Write == nil || results[deleteIndex].Write.RowsAffected != 1 || results[deleteIndex+1].Query == nil || stateGuard >= 0 && results[stateGuard].Query == nil {
		return false, errors.New("invalid scheduled email storage response")
	}
	if ignoreExistingMessageID && results[2].Query == nil {
		return false, errors.New("invalid scheduled email storage response")
	}
	for i, result := range results {
		if i != 1 && i != deleteIndex+1 && i != stateGuard && !(ignoreExistingMessageID && i == 2) && result.Write == nil {
			return false, errors.New("invalid scheduled email storage response")
		}
	}
	return true, nil
}
