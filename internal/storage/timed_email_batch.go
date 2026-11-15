package storage

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/rqlite/gorqlite"
)

// TimedEmailCapture captures immediately when Due is zero or in the past.
type TimedEmailCapture struct {
	Capture EmailCapture
	Due     time.Time
}

type timedEmailGroup struct {
	due      time.Time
	captures []EmailCapture
	first    *preparedEmail
}

type timedEmailSuppression struct {
	keys          [][]string
	callbackSetup *emailCallbackSetup
	callbackErr   error
}

func prepareTimedEmailSuppression(ctx context.Context, environmentID string, captures []TimedEmailCapture) (*timedEmailSuppression, error) {
	all := make([]EmailCapture, len(captures))
	for i, timed := range captures {
		all[i] = timed.Capture
	}
	keys, err := emailSuppressionKeys(all)
	if err != nil {
		return nil, err
	}
	// Preserve policy validation for future-only requests. Managed policy uses
	// the DB's one connection, so load it before the transaction and defer any
	// error until the suppression decision is made.
	setup, callbackErr := loadEmailCallbackSetup(ctx, environmentID)
	return &timedEmailSuppression{keys: keys, callbackSetup: setup, callbackErr: callbackErr}, nil
}

// StoreTimedEmailCaptures commits immediate captures and future queue entries
// together. tokenID is required for local-account workspaces.
func StoreTimedEmailCaptures(ctx context.Context, environmentID, tokenID string, captures []TimedEmailCapture, username *string) error {
	return storeTimedEmailCaptures(ctx, environmentID, tokenID, "", captures, username, false)
}

// StoreTimedEmailCapturesRejectingSuppressions rejects the entire request when
// any explicit envelope contains a locally suppressed recipient. Future work is
// checked at submission and is not checked again on release.
func StoreTimedEmailCapturesRejectingSuppressions(ctx context.Context, environmentID, tokenID string, captures []TimedEmailCapture, username *string) error {
	if err := validateSuppressionWriteScope(environmentID, tokenID); err != nil {
		return err
	}
	return storeTimedEmailCaptures(ctx, environmentID, tokenID, "", captures, username, true)
}

// StoreTimedEmailCapturesInBatch associates future work with an issued ID.
// Immediate captures commit in the same transaction and are only accepted
// while the batch is active, since already captured messages cannot be paused.
func StoreTimedEmailCapturesInBatch(ctx context.Context, environmentID, tokenID, batchID string, captures []TimedEmailCapture, username *string, rejectSuppressed bool) error {
	if batchID == "" {
		return ErrScheduledEmailBatchNotFound
	}
	if rejectSuppressed {
		if err := validateSuppressionWriteScope(environmentID, tokenID); err != nil {
			return err
		}
	}
	return storeTimedEmailCaptures(ctx, environmentID, tokenID, batchID, captures, username, rejectSuppressed)
}

func storeTimedEmailCaptures(ctx context.Context, environmentID, tokenID, batchID string, captures []TimedEmailCapture, username *string, rejectSuppressed bool) error {
	if err := validateTimedEmailScope(environmentID, tokenID); err != nil {
		return err
	}
	if len(captures) == 0 || len(captures) > MaxEmailBatchMessages {
		return ErrEmailBatchTooLarge
	}

	now := time.Now().UTC()
	total := 0
	var immediate []*preparedEmail
	var immediateCaptures []EmailCapture
	groups := make(map[int64]*timedEmailGroup)
	for _, timed := range captures {
		if err := ctx.Err(); err != nil {
			return err
		}
		weight := EmailCaptureWeight(timed.Capture)
		if weight > MaxEmailBatchBytes-total {
			return ErrEmailBatchTooLarge
		}
		total += weight
		prepared, err := prepareEmail(ctx, environmentID, timed.Capture, username)
		if err != nil {
			return err
		}
		if prepared == nil {
			return ErrInvalidScheduledEmail
		}
		if timed.Due.IsZero() || !timed.Due.After(now) {
			immediate = append(immediate, prepared)
			immediateCaptures = append(immediateCaptures, timed.Capture)
			continue
		}
		if environmentID != "" {
			timed.Capture.CallbackRecipientSelectionKnown = true
		}
		key := timed.Due.UnixMilli()
		group := groups[key]
		if group == nil {
			group = &timedEmailGroup{due: timed.Due, first: prepared}
			groups[key] = group
		}
		group.captures = append(group.captures, timed.Capture)
	}
	if len(groups) > MaxScheduledEmails {
		return ErrScheduledEmailLimit
	}
	var suppression *timedEmailSuppression
	if rejectSuppressed {
		var err error
		suppression, err = prepareTimedEmailSuppression(ctx, environmentID, captures)
		if err != nil {
			return err
		}
	} else if err := prepareEmailCallbackJobs(ctx, environmentID, immediate); err != nil {
		return err
	}
	keys := make([]int64, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	queued := make([]scheduledEmailInsert, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		entry, err := newScheduledEmailInsertForBatch(environmentID, batchID, group.captures, group.first, username, group.due, now, false)
		if err != nil {
			return err
		}
		queued = append(queued, entry)
	}

	var err error
	if sqlDriver == "rqlite" {
		_, err = storeRqliteTimedEmailBatch(ctx, immediate, queued, "", batchID)
	} else {
		_, err = storeSQLiteTimedEmailBatch(ctx, environmentID, tokenID, immediate, queued, "", suppression, batchID)
	}
	if err != nil {
		return err
	}
	finishTimedEmailCaptures(ctx, environmentID, immediate, immediateCaptures, username)
	return nil
}

func validateTimedEmailScope(environmentID, tokenID string) error {
	if config.WorkspaceEnabled() {
		if environmentID == "" {
			return ErrEnvironmentNotFound
		}
		if !config.OpenWorkspace && tokenID == "" {
			return ErrInvalidToken
		}
	} else if environmentID != "" || tokenID != "" {
		return ErrEnvironmentNotFound
	}
	if sqlDriver == "rqlite" && environmentID != "" {
		return errors.New("scoped capture requires transactional SQLite")
	}
	return nil
}

func finishTimedEmailCaptures(ctx context.Context, environmentID string, immediate []*preparedEmail, immediateCaptures []EmailCapture, username *string) {
	for i, item := range immediate {
		if environmentID != "" {
			scopedevents.NotifyCapture(environmentID, "email", item.id)
		} else if _, err := finishStandaloneEmail(ctx, item, immediateCaptures[i], username); err != nil {
			// The capture transaction has committed and cannot be retried safely.
			logger.Log().Warn("[db] email post-capture action failed")
		}
	}
}

// duplicateMessageID is used only for standalone SMTP batches with an immediate capture.
func storeSQLiteTimedEmailBatch(ctx context.Context, environmentID, tokenID string, immediate []*preparedEmail, queued []scheduledEmailInsert, duplicateMessageID string, suppression *timedEmailSuppression, batchID string) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if batchID != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("scheduled_email_batches")+` WHERE 0`); err != nil {
			return false, err
		}
		outcome := checkScheduledBatchForEnqueue(ctx, tx, environmentID, batchID, len(immediate), time.Now())
		if err := scheduledBatchAccess(ctx, tx, environmentID, tokenID, access.WriteMessages); err != nil {
			return false, err
		}
		if outcome != nil {
			return false, outcome
		}
	}
	if suppression != nil {
		// Lock before reading the list so changes to it cannot race this batch.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_suppressions")+` WHERE 0`); err != nil {
			return false, err
		}
		if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
			return false, err
		}
		suppressed, err := emailSuppressedCaptures(ctx, tx, environmentID, suppression.keys)
		if err != nil {
			return false, err
		}
		for _, blocked := range suppressed {
			if blocked {
				if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
					return false, err
				}
				return false, ErrEmailRecipientSuppressed
			}
		}
		if suppression.callbackErr != nil {
			if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
				return false, err
			}
			return false, suppression.callbackErr
		}
		if err := prepareEmailCallbackJobsFromSetup(ctx, suppression.callbackSetup, immediate); err != nil {
			if authErr := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); authErr != nil {
				return false, authErr
			}
			return false, err
		}
	}
	if duplicateMessageID != "" {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("mailbox")+` WHERE MessageID = ?)`, duplicateMessageID).Scan(&exists); err != nil {
			return false, err
		}
		if exists {
			return false, nil
		}
	}
	for _, item := range immediate {
		if err := insertPreparedEmail(ctx, tx, environmentID, item); err != nil {
			return false, err
		}
	}
	for _, entry := range queued {
		result, err := tx.ExecContext(ctx, entry.query, entry.args...)
		if err != nil {
			return false, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return false, err
		}
		if count != 1 {
			if suppression != nil {
				if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
					return false, err
				}
			}
			return false, ErrScheduledEmailLimit
		}
	}
	if environmentID != "" {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			return false, ErrEnvironmentNotFound
		}
		if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
			return false, err
		}
	}
	if batchID != "" {
		outcome := checkScheduledBatchForEnqueue(ctx, tx, environmentID, batchID, len(immediate), time.Now())
		if err := scheduledBatchAccess(ctx, tx, environmentID, tokenID, access.WriteMessages); err != nil {
			return false, err
		}
		if outcome != nil {
			return false, outcome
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

func storeRqliteTimedEmailBatch(ctx context.Context, immediate []*preparedEmail, queued []scheduledEmailInsert, duplicateMessageID, batchID string) (bool, error) {
	statements := make([]gorqlite.ParameterizedStatement, 0, 2*(len(immediate)+len(queued)))
	guards := make(map[int]bool, len(queued))
	batchGuard := -1
	duplicateGuard := -1
	if batchID != "" {
		batchGuard = len(statements)
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     `SELECT CASE WHEN EXISTS(SELECT 1 FROM ` + tenant("scheduled_email_batches") + ` WHERE ID = ? AND EnvironmentID = '' AND ` + scheduledBatchIntegritySQL("") + ` AND Expires > ? AND (? = 0 OR Status = '')) THEN 1 ELSE json('scheduled batch unavailable') END`,
			Arguments: []any{batchID, time.Now().UnixMilli(), len(immediate)},
		})
	}
	if duplicateMessageID != "" {
		duplicateGuard = len(statements)
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     `SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM ` + tenant("mailbox") + ` WHERE MessageID = ?) THEN 1 ELSE json('duplicate smtp batch') END`,
			Arguments: []any{duplicateMessageID},
		})
	}
	insertTag, insertLink := capturedEmailTagSQL("")
	for _, item := range immediate {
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
	for _, entry := range queued {
		statements = append(statements, gorqlite.ParameterizedStatement{Query: entry.query, Arguments: entry.args})
		guards[len(statements)] = true
		statements = append(statements, gorqlite.ParameterizedStatement{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled email queue full') END`})
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		if batchGuard >= 0 && len(results) > batchGuard && results[batchGuard].Err != nil {
			if checkErr := checkScheduledBatchForEnqueue(ctx, db, "", batchID, len(immediate), time.Now()); checkErr != nil {
				return false, checkErr
			}
			return false, ErrScheduledEmailBatchConflict
		}
		if duplicateGuard >= 0 && len(results) > duplicateGuard && results[duplicateGuard].Err != nil {
			var exists float64 // rqlite returns numeric query results as float64.
			if queryErr := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("mailbox")+` WHERE MessageID = ?)`, duplicateMessageID).Scan(&exists); queryErr != nil {
				return false, queryErr
			}
			if exists == 1 {
				return false, nil
			}
			if exists != 0 {
				return false, errors.New("invalid timed email storage response")
			}
		}
		for i, result := range results {
			if result.Err != nil {
				if guards[i] {
					return false, ErrScheduledEmailLimit
				}
				break
			}
		}
		return false, err
	}
	if len(results) != len(statements) {
		return false, errors.New("invalid timed email storage response")
	}
	for i, result := range results {
		query := guards[i] || i == batchGuard || i == duplicateGuard
		if query && result.Query == nil || !query && result.Write == nil {
			return false, errors.New("invalid timed email storage response")
		}
	}
	return true, nil
}
