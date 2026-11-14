package storage

import (
	"context"
	"fmt"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// An empty token ID is reserved for the open-workspace and standalone callers.
func twilioSMSPredicate(token ServiceToken, account, id string) (string, []any) {
	query := `m.ID = ? AND m.AccountSID = ?`
	args := []any{id, account}
	if token.EnvironmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "sms", LegacyEnvironmentID, token.EnvironmentID)
		query += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM %s WHERE ID = ?)`, tenant("project_environments"))
		args = append(args, token.EnvironmentID)
		if token.ID != "" {
			// SQLite evaluates its clock while executing the write, after acquiring
			// the write lock, so a credential that expires while waiting cannot act.
			query += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM %s WHERE ID = ? AND EnvironmentID = ? AND Role = ? AND Revoked = 0 AND Expires > CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER))`, tenant("service_tokens"))
			args = append(args, token.ID, token.EnvironmentID, string(access.Developer))
		}
	}
	return query, args
}

// DeleteTwilioSMS checks account and scope in the statement that deletes the capture.
func DeleteTwilioSMS(ctx context.Context, token ServiceToken, account, id string) error {
	predicate, args := twilioSMSPredicate(token, account, id)
	query := fmt.Sprintf(`DELETE FROM %s AS m WHERE %s`, tenant("sms_mailbox"), predicate)
	result, err := db.ExecContext(ctx, query, args...)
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
	if token.EnvironmentID == "" {
		broadcast("sms_delete", id)
		markDatabaseAction()
	} else {
		scopedevents.Notify(token.EnvironmentID)
	}
	return nil
}
