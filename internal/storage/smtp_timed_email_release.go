package storage

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rqlite/gorqlite"
)

func releaseSMTPTimedEmail(ctx context.Context, id, environmentID, encoded string, now time.Time, payload scheduledPayload) error {
	timed := payload.SMTPTimed
	if len(payload.Captures) != 0 || payload.UniqueCapture != nil || timed == nil || len(timed.Items) == 0 || len(timed.Items) > MaxEmailBatchMessages ||
		timed.IgnoreDuplicate && (environmentID != "" || timed.MessageID == "") || !timed.IgnoreDuplicate && (timed.MessageID != "" || timed.DuplicateChecked) {
		return ErrInvalidScheduledEmail
	}
	total, readyCount := 0, 0
	var previous int64
	for _, item := range timed.Items {
		if item.Due <= 0 || item.Due < previous {
			return ErrInvalidScheduledEmail
		}
		previous = item.Due
		weight := EmailCaptureWeight(item.Capture)
		if weight > MaxEmailBatchBytes-total {
			return ErrEmailBatchTooLarge
		}
		total += weight
		if item.Due <= now.UnixMilli() {
			readyCount++
		}
	}
	if readyCount == 0 {
		return ErrInvalidScheduledEmail
	}
	prepared := make([]*preparedEmail, 0, readyCount)
	captures := make([]EmailCapture, 0, readyCount)
	for _, item := range timed.Items[:readyCount] {
		item.Capture = scheduledCaptureForRelease(environmentID, item.Capture)
		message, err := prepareEmail(ctx, environmentID, item.Capture, payload.Username)
		if err != nil {
			return err
		}
		if message == nil || timed.IgnoreDuplicate && message.messageID != timed.MessageID {
			return ErrInvalidScheduledEmail
		}
		prepared = append(prepared, message)
		captures = append(captures, item.Capture)
	}
	if err := prepareEmailCallbackJobs(ctx, environmentID, prepared); err != nil {
		return err
	}
	remaining := timed.Items[readyCount:]
	var next string
	if len(remaining) > 0 {
		updated := *timed
		updated.Items = remaining
		if updated.IgnoreDuplicate {
			updated.DuplicateChecked = true
		}
		encodedNext, err := json.Marshal(scheduledPayload{Username: payload.Username, SMTPTimed: &updated})
		if err != nil || len(encodedNext) > maxScheduledPayloadBytes {
			return ErrInvalidScheduledEmail
		}
		next = string(encodedNext)
	}
	query, args := smtpTimedQueueMutation(id, environmentID, encoded, now, next, remaining)
	checkDuplicate := timed.IgnoreDuplicate && !timed.DuplicateChecked
	var released bool
	var err error
	if sqlDriver == "rqlite" {
		released, err = releaseRqliteSMTPTimedEmail(ctx, id, environmentID, encoded, now, query, args, prepared, checkDuplicate, timed.MessageID)
	} else {
		released, err = releaseSQLiteSMTPTimedEmail(ctx, id, environmentID, query, args, next, prepared, checkDuplicate, timed.MessageID)
	}
	if err != nil || !released {
		return err
	}
	finishTimedEmailCaptures(ctx, environmentID, prepared, captures, payload.Username)
	return nil
}

func smtpTimedQueueMutation(id, environmentID, encoded string, now time.Time, next string, remaining []scheduledSMTPItem) (string, []any) {
	queue := tenant("scheduled_emails")
	if len(remaining) == 0 {
		return `DELETE FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ? AND Payload = ? AND Due <= ? AND RetryAfter <= ?`,
			[]any{id, environmentID, encoded, now.UnixMilli(), now.UnixMilli()}
	}
	return `UPDATE ` + queue + ` SET Due = ?, Count = ?, Payload = ?, Size = ?, Attempts = 0, RetryAfter = 0 WHERE ID = ? AND EnvironmentID = ? AND Payload = ? AND Due <= ? AND RetryAfter <= ?`,
		[]any{remaining[0].Due, len(remaining), next, len(next), id, environmentID, encoded, now.UnixMilli(), now.UnixMilli()}
}

func releaseSQLiteSMTPTimedEmail(ctx context.Context, id, environmentID, query string, args []any, next string, prepared []*preparedEmail, checkDuplicate bool, messageID string) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	if count != 1 {
		return false, errors.New("invalid scheduled email storage response")
	}
	if checkDuplicate {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("mailbox")+` WHERE MessageID = ?)`, messageID).Scan(&exists); err != nil {
			return false, err
		}
		if exists {
			if next != "" {
				result, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("scheduled_emails")+` WHERE ID = ? AND EnvironmentID = ? AND Payload = ?`, id, environmentID, next)
				if err != nil {
					return false, err
				}
				count, err := result.RowsAffected()
				if err != nil || count != 1 {
					return false, errors.New("invalid scheduled email storage response")
				}
			}
			return false, tx.Commit()
		}
	}
	for _, item := range prepared {
		if err := insertPreparedEmail(ctx, tx, environmentID, item); err != nil {
			return false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func releaseRqliteSMTPTimedEmail(ctx context.Context, id, environmentID, encoded string, now time.Time, query string, args []any, prepared []*preparedEmail, checkDuplicate bool, messageID string) (bool, error) {
	if environmentID != "" {
		return false, ErrEnvironmentNotFound
	}
	statements := []gorqlite.ParameterizedStatement{
		{Query: query, Arguments: args},
		{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled smtp no longer pending') END`},
	}
	if checkDuplicate {
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query: `SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM ` + tenant("mailbox") + ` WHERE MessageID = ?) THEN 1 ELSE json('duplicate smtp batch') END`, Arguments: []any{messageID},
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
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		checkPending := len(results) > 1 && results[1].Err != nil
		if checkDuplicate && len(results) > 2 && results[2].Err != nil {
			remove := `DELETE FROM ` + tenant("scheduled_emails") + ` WHERE ID = ? AND EnvironmentID = ? AND Payload = ? AND Due <= ? AND RetryAfter <= ? AND EXISTS(SELECT 1 FROM ` + tenant("mailbox") + ` WHERE MessageID = ?)`
			result, deleteErr := db.ExecContext(ctx, remove, id, environmentID, encoded, now.UnixMilli(), now.UnixMilli(), messageID)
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
			var pending float64
			lookup := `SELECT EXISTS(SELECT 1 FROM ` + tenant("scheduled_emails") + ` WHERE ID = ? AND EnvironmentID = ? AND Payload = ? AND Due <= ? AND RetryAfter <= ?)`
			if queryErr := db.QueryRowContext(ctx, lookup, id, environmentID, encoded, now.UnixMilli(), now.UnixMilli()).Scan(&pending); queryErr != nil {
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
	if len(results) != len(statements) || results[0].Write == nil || results[0].Write.RowsAffected != 1 || results[1].Query == nil {
		return false, errors.New("invalid scheduled email storage response")
	}
	for i, result := range results {
		isQuery := i == 1 || checkDuplicate && i == 2
		if isQuery && result.Query == nil || !isQuery && result.Write == nil {
			return false, errors.New("invalid scheduled email storage response")
		}
	}
	return true, nil
}
