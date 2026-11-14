package storage

import (
	"context"
	"errors"
	"time"

	"github.com/rqlite/gorqlite"
)

// The guard and all captures run in the same rqlite transaction. A concurrent
// cancellation or another worker makes the guard fail before any insert.
func releaseRqliteScheduledEmail(ctx context.Context, id, environmentID string, now time.Time, prepared []*preparedEmail) (bool, error) {
	if environmentID != "" {
		return false, ErrEnvironmentNotFound
	}
	queue := tenant("scheduled_emails")
	statements := []gorqlite.ParameterizedStatement{
		{Query: `UPDATE ` + queue + ` SET RetryAfter = RetryAfter WHERE ID = ? AND EnvironmentID = ? AND Due <= ? AND RetryAfter <= ?`, Arguments: []any{id, environmentID, now.UnixMilli(), now.UnixMilli()}},
		{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled email no longer pending') END`},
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
	statements = append(statements, gorqlite.ParameterizedStatement{Query: `DELETE FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ?`, Arguments: []any{id, environmentID}})
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		if len(results) > 1 && results[1].Err != nil {
			var pending float64 // rqlite represents numeric results as float64.
			query := `SELECT EXISTS(SELECT 1 FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ? AND Due <= ? AND RetryAfter <= ?)`
			if queryErr := db.QueryRowContext(ctx, query, id, environmentID, now.UnixMilli(), now.UnixMilli()).Scan(&pending); queryErr != nil {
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
	if len(results) != len(statements) || results[0].Write == nil || results[0].Write.RowsAffected != 1 || results[1].Query == nil || results[len(results)-1].Write == nil || results[len(results)-1].Write.RowsAffected != 1 {
		return false, errors.New("invalid scheduled email storage response")
	}
	for i, result := range results {
		if i != 1 && result.Write == nil {
			return false, errors.New("invalid scheduled email storage response")
		}
	}
	return true, nil
}
