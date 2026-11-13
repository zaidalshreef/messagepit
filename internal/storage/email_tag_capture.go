package storage

import (
	"context"
	"database/sql"
)

// The NOT NULL link forces the enclosing transaction to fail if the tag row
// cannot be found after insertion, including in an atomic rqlite batch.
func capturedEmailTagSQL(scope string) (string, string) {
	insertTag := `INSERT INTO ` + tenant("tags") + ` (Name, EnvironmentID) VALUES (?, ?) ON CONFLICT DO NOTHING`
	indexScope := `EnvironmentID <> ''`
	if scope == "" {
		indexScope = `EnvironmentID = ''`
	}
	insertLink := `INSERT INTO ` + tenant("message_tags") + ` (ID, TagID) VALUES (?, (SELECT ID FROM ` + tenant("tags") + ` WHERE EnvironmentID = ? AND ` + indexScope + ` AND Name = ? COLLATE BINARY))`
	return insertTag, insertLink
}

func insertCapturedEmailTags(ctx context.Context, tx *sql.Tx, environmentID, id string, tags []string) error {
	scope := emailTagScope(environmentID)
	insertTag, insertLink := capturedEmailTagSQL(scope)
	for _, tag := range tags {
		if _, err := tx.ExecContext(ctx, insertTag, tag, scope); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insertLink, id, scope, tag); err != nil {
			return err
		}
	}
	return nil
}
