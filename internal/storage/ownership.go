package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

var ErrRecordNotFound = errors.New("captured record not found")

// addOwnership records the environment in the same transaction as the data.
func addOwnership(ctx context.Context, tx *sql.Tx, kind, id, environmentID, correlationID string) error {
	if !ValidCorrelationID(correlationID) {
		return ErrInvalidCorrelationID
	}
	query := fmt.Sprintf(`INSERT INTO %s (Kind, RecordID, EnvironmentID) SELECT ?, ?, ID FROM %s WHERE ID = ?`, tenant("message_ownership"), tenant("project_environments"))
	result, err := tx.ExecContext(ctx, query, kind, id, environmentID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrEnvironmentNotFound
	}
	if correlationID != "" {
		query := fmt.Sprintf(`INSERT INTO %s (Kind, RecordID, CorrelationID, Created) VALUES (?, ?, ?, ?)`, tenant("capture_correlations"))
		if _, err := tx.ExecContext(ctx, query, kind, id, correlationID, time.Now().UnixMilli()); err != nil {
			return err
		}
		// Keep even expired rows current until cleanup removes them. This avoids
		// missed captures if the host clock jumps forward and then backward.
		query = fmt.Sprintf(`UPDATE %s SET
			EmailSeen = CASE WHEN ? = 'email' THEN 1 ELSE EmailSeen END,
			SMSSeen = CASE WHEN ? = 'sms' THEN 1 ELSE SMSSeen END,
			WebhookSeen = CASE WHEN ? = 'webhook' THEN 1 ELSE WebhookSeen END
			WHERE EnvironmentID = ? AND CorrelationID = ?`, tenant("correlation_observations"))
		if _, err := tx.ExecContext(ctx, query, kind, kind, kind, environmentID, correlationID); err != nil {
			return err
		}
	}
	return nil
}

type recordExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// saveRecord atomically saves a scoped record and its ownership, or saves a
// standalone record without changing the existing standalone workflow.
func saveRecord(ctx context.Context, environmentID, tokenID, kind, id, correlationID string, save func(recordExecer) error) error {
	return saveRecordWithNotification(ctx, environmentID, tokenID, kind, id, correlationID, true, save)
}

func saveRecordWithNotification(ctx context.Context, environmentID, tokenID, kind, id, correlationID string, notifyCapture bool, save func(recordExecer) error) error {
	if environmentID == "" {
		return save(db)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := save(tx); err != nil {
		return err
	}
	if err := addOwnership(ctx, tx, kind, id, environmentID, correlationID); err != nil {
		return err
	}
	if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if kind == "sms" && notifyCapture {
		scopedevents.NotifyCapture(environmentID, kind, id)
	} else {
		scopedevents.Notify(environmentID)
	}
	return nil
}

// checkCaptureToken rechecks a previously authenticated service identity after
// the transaction has acquired its write lock. An empty ID denotes a trusted
// in-process or open-workspace capture, not an unauthenticated service request.
func checkCaptureToken(ctx context.Context, tx *sql.Tx, environmentID, tokenID string) error {
	if tokenID == "" {
		return nil
	}
	query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE ID = ? AND EnvironmentID = ? AND Role = ? AND Revoked = 0 AND Expires > ?)`, tenant("service_tokens"))
	var allowed bool
	if err := tx.QueryRowContext(ctx, query, tokenID, environmentID, string(access.Developer), time.Now().UnixMilli()).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrInvalidToken
	}
	return nil
}

// ownershipPredicate treats records without an ownership row as legacy data.
func ownershipPredicate(idColumn string) string {
	return fmt.Sprintf(`COALESCE((SELECT EnvironmentID FROM %s WHERE Kind = ? AND RecordID = %s), ?) = ?`, tenant("message_ownership"), idColumn)
}

// RecordInEnvironment checks both existence and ownership without exposing other environments.
func RecordInEnvironment(ctx context.Context, kind, id, environmentID string) (bool, error) {
	var table string
	switch kind {
	case "email":
		table = tenant("mailbox")
	case "sms":
		table = tenant("sms_mailbox")
	case "webhook":
		table = tenant("webhook_requests")
	default:
		return false, ErrInvalidProject
	}
	if environmentID == "" {
		return false, ErrEnvironmentNotFound
	}
	query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s AS m WHERE m.ID = ? AND %s)`, table, ownershipPredicate("m.ID"))
	var exists int
	err := db.QueryRowContext(ctx, query, id, kind, LegacyEnvironmentID, environmentID).Scan(&exists)
	return exists == 1, err
}

// DeleteEnvironmentRecord deletes one record only when it belongs to the given environment.
func DeleteEnvironmentRecord(ctx context.Context, kind, id, environmentID string) error {
	var table string
	var related []string
	switch kind {
	case "email":
		table, related = "mailbox", []string{"mailbox_data", "message_tags"}
	case "sms":
		table = "sms_mailbox"
	case "webhook":
		table = "webhook_requests"
	default:
		return ErrRecordNotFound
	}
	if environmentID == "" {
		return ErrRecordNotFound
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	selection := fmt.Sprintf(`SELECT m.ID FROM %s m WHERE m.ID = ? AND %s`, tenant(table), ownershipPredicate("m.ID"))
	args := []any{id, kind, LegacyEnvironmentID, environmentID}
	for _, name := range related {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, tenant(name), selection), args...); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, tenant(table), selection), args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrRecordNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if kind == "email" {
		logMessagesDeleted(1)
	}
	scopedevents.Notify(environmentID)
	return nil
}
