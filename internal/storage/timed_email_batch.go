package storage

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/coreydaley/messagepit/config"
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

// StoreTimedEmailCaptures commits immediate captures and future queue entries
// together. tokenID is required for local-account workspaces.
func StoreTimedEmailCaptures(ctx context.Context, environmentID, tokenID string, captures []TimedEmailCapture, username *string) error {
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
	keys := make([]int64, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	queued := make([]scheduledEmailInsert, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		entry, err := newScheduledEmailInsert(environmentID, group.captures, group.first, username, group.due, now, false)
		if err != nil {
			return err
		}
		queued = append(queued, entry)
	}

	var err error
	if sqlDriver == "rqlite" {
		err = storeRqliteTimedEmailBatch(ctx, immediate, queued)
	} else {
		err = storeSQLiteTimedEmailBatch(ctx, environmentID, tokenID, immediate, queued)
	}
	if err != nil {
		return err
	}
	for i, item := range immediate {
		if environmentID != "" {
			scopedevents.NotifyCapture(environmentID, "email", item.id)
		} else if _, err := finishStandaloneEmail(ctx, item, immediateCaptures[i], username); err != nil {
			// The capture transaction has committed and cannot be retried safely.
			logger.Log().Warn("[db] email post-capture action failed")
		}
	}
	return nil
}

func storeSQLiteTimedEmailBatch(ctx context.Context, environmentID, tokenID string, immediate []*preparedEmail, queued []scheduledEmailInsert) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, item := range immediate {
		if err := insertPreparedEmail(ctx, tx, environmentID, item); err != nil {
			return err
		}
	}
	for _, entry := range queued {
		result, err := tx.ExecContext(ctx, entry.query, entry.args...)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrScheduledEmailLimit
		}
	}
	if environmentID != "" {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrEnvironmentNotFound
		}
		if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func storeRqliteTimedEmailBatch(ctx context.Context, immediate []*preparedEmail, queued []scheduledEmailInsert) error {
	statements := make([]gorqlite.ParameterizedStatement, 0, 2*(len(immediate)+len(queued)))
	guards := make(map[int]bool, len(queued))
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
		for i, result := range results {
			if result.Err != nil {
				if guards[i] {
					return ErrScheduledEmailLimit
				}
				break
			}
		}
		return err
	}
	if len(results) != len(statements) {
		return errors.New("invalid timed email storage response")
	}
	for i, result := range results {
		if guards[i] && result.Query == nil || !guards[i] && result.Write == nil {
			return errors.New("invalid timed email storage response")
		}
	}
	return nil
}
