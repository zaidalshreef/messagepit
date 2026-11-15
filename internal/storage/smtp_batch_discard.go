package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"time"

	"github.com/rqlite/gorqlite"
)

type scheduledBatchRowsQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// controlledDiscardCutoff identifies recipients that can no longer be
// resumed under the current state. An active batch has no discarded work.
func controlledDiscardCutoff(status string, now time.Time) (int64, bool) {
	switch status {
	case "cancel":
		return now.UnixMilli(), true
	case "pause":
		return now.Add(-scheduledEmailPauseExpiry).UnixMilli(), true
	default:
		return 0, false
	}
}

func scheduledBatchStatusGuard(environmentID, batchID, status string) gorqlite.ParameterizedStatement {
	return gorqlite.ParameterizedStatement{
		Query:     `SELECT CASE WHEN EXISTS(SELECT 1 FROM ` + tenant("scheduled_email_batches") + ` WHERE EnvironmentID = ? AND ID = ? AND ` + scheduledBatchIntegritySQL("") + ` AND Status = ?) THEN 1 ELSE json('scheduled email batch changed') END`,
		Arguments: []any{environmentID, batchID, status},
	}
}

// Prepare optimistic mutations for work already discarded by a batch control.
// SMTP recipient schedules share a row, so trim only the due recipients and
// retain both later recipients and their transaction-wide duplicate decision.
// The third result is the earliest retained due time in a partially trimmed row.
func scheduledBatchDiscardPlans(ctx context.Context, queryer scheduledBatchRowsQueryer, environmentID, batchID, status, onlyID string, now time.Time) ([]gorqlite.ParameterizedStatement, int64, int64, error) {
	cutoff, controlled := controlledDiscardCutoff(status, now)
	if !controlled {
		return nil, 0, 0, nil
	}
	query := `SELECT ID, Payload, Due, Count FROM ` + tenant("scheduled_emails") + ` WHERE EnvironmentID = ? AND BatchID = ? AND Due <= ?`
	args := []any{environmentID, batchID, cutoff}
	if onlyID != "" {
		query += ` AND ID = ?`
		args = append(args, onlyID)
	}
	rows, err := queryer.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, cutoff, 0, err
	}
	defer rows.Close()
	var plans []gorqlite.ParameterizedStatement
	var earliestRemaining int64
	for rows.Next() {
		var id, encoded string
		var due float64
		var count int
		if err := rows.Scan(&id, &encoded, &due, &count); err != nil {
			return nil, cutoff, 0, err
		}
		if id == "" || len(encoded) > maxScheduledPayloadBytes || due <= 0 || due >= 1<<52 || math.Trunc(due) != due || count < 1 || count > MaxEmailBatchMessages {
			return nil, cutoff, 0, ErrInvalidScheduledEmail
		}
		var payload scheduledPayload
		if json.Unmarshal([]byte(encoded), &payload) != nil || payload.Batch == nil || payload.Batch.ID != batchID || len(payload.Captures) != 0 || payload.SMTPTimed != nil || payload.UniqueCapture != nil {
			return nil, cutoff, 0, ErrInvalidScheduledEmail
		}
		var next string
		var remaining []scheduledSMTPItem
		if timed := payload.Batch.SMTPTimed; timed != nil {
			if len(payload.Batch.Captures) != 0 || len(timed.Items) != count || int64(due) != timed.Items[0].Due || timed.IgnoreDuplicate && (environmentID != "" || timed.MessageID == "") || !timed.IgnoreDuplicate && (timed.MessageID != "" || timed.DuplicateChecked) {
				return nil, cutoff, 0, ErrInvalidScheduledEmail
			}
			var previous int64
			for _, item := range timed.Items {
				if item.Due <= 0 || item.Due < previous {
					return nil, cutoff, 0, ErrInvalidScheduledEmail
				}
				previous = item.Due
				if item.Due > cutoff {
					remaining = append(remaining, item)
				}
			}
			if len(remaining) > 0 {
				if earliestRemaining == 0 || remaining[0].Due < earliestRemaining {
					earliestRemaining = remaining[0].Due
				}
				updated := *timed
				updated.Items = remaining
				data, err := json.Marshal(scheduledPayload{Username: payload.Username, Batch: &scheduledBatchPayload{ID: batchID, SMTPTimed: &updated}})
				if err != nil || len(data) > maxScheduledPayloadBytes {
					return nil, cutoff, 0, ErrInvalidScheduledEmail
				}
				next = string(data)
			}
		} else if len(payload.Batch.Captures) != count {
			return nil, cutoff, 0, ErrInvalidScheduledEmail
		}
		queue := tenant("scheduled_emails")
		guard := ` WHERE ID = ? AND EnvironmentID = ? AND BatchID = ? AND Payload = ? AND Due = ? AND EXISTS (SELECT 1 FROM ` + tenant("scheduled_email_batches") + ` AS b WHERE b.ID = ` + queue + `.BatchID AND b.EnvironmentID = ` + queue + `.EnvironmentID AND ` + scheduledBatchIntegritySQL("b") + ` AND b.Status = ?)`
		if next == "" {
			plans = append(plans, gorqlite.ParameterizedStatement{Query: `DELETE FROM ` + queue + guard, Arguments: []any{id, environmentID, batchID, encoded, int64(due), status}})
		} else {
			plans = append(plans, gorqlite.ParameterizedStatement{Query: `UPDATE ` + queue + ` SET Due = ?, Count = ?, Payload = ?, Size = ?, Attempts = 0, RetryAfter = 0` + guard, Arguments: []any{remaining[0].Due, len(remaining), next, len(next), id, environmentID, batchID, encoded, int64(due), status}})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, cutoff, 0, err
	}
	return plans, cutoff, earliestRemaining, nil
}

func applySQLiteBatchDiscards(ctx context.Context, tx *sql.Tx, plans []gorqlite.ParameterizedStatement) error {
	for _, plan := range plans {
		result, err := tx.ExecContext(ctx, plan.Query, plan.Arguments...)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrScheduledEmailBatchConflict
		}
	}
	return nil
}
