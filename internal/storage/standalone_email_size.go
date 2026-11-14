package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/coreydaley/messagepit/config"
)

// StandaloneEmailDeclaredSize reports the decoded size saved with one capture.
// It does not provide a snapshot across the standalone chunk reader's queries.
func StandaloneEmailDeclaredSize(ctx context.Context, id string) (int64, error) {
	if config.WorkspaceEnabled() || id == "" || id == "latest" {
		return 0, ErrRecordNotFound
	}
	query := fmt.Sprintf(`SELECT m.Size FROM %s m JOIN %s d ON d.ID=m.ID WHERE m.ID=?`, tenant("mailbox"), tenant("mailbox_data"))
	var size int64
	if err := db.QueryRowContext(ctx, query, id).Scan(&size); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrRecordNotFound
		}
		return 0, err
	}
	if size < 0 {
		return 0, unreadableCapture("email")
	}
	return size, ctx.Err()
}
