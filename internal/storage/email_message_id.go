package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var ErrAmbiguousMessageID = errors.New("multiple captures have the same message ID")

// FindEmailByMessageID finds one capture from a given application adapter.
// An empty environment selects standalone storage.
func FindEmailByMessageID(ctx context.Context, environmentID, messageID, username string) (string, error) {
	query := fmt.Sprintf(`SELECT m.ID FROM %s m WHERE m.MessageID = ? AND json_extract(m.Metadata, '$.Username') = ?`, tenant("mailbox"))
	args := []any{messageID, username}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	query += ` LIMIT 2`
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return "", preferContextError(ctx, err)
	}
	defer rows.Close()
	var id string
	if rows.Next() {
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
	}
	if rows.Next() {
		return "", ErrAmbiguousMessageID
	}
	if err := rows.Err(); err != nil {
		return "", preferContextError(ctx, err)
	}
	if id == "" {
		return "", sql.ErrNoRows
	}
	return id, ctx.Err()
}
