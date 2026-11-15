package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailaddress"
)

const (
	MaxEmailSuppressionChanges         = 1000
	MaxEmailSuppressionsPerEnvironment = 10000
)

var (
	ErrEmailSuppressionsUnavailable   = errors.New("email suppressions require a workspace with transactional SQLite")
	ErrInvalidEmailSuppressionChanges = errors.New("email suppression batch exceeds limits")
	ErrEmailSuppressionLimit          = errors.New("email suppression limit reached")
)

// EmailSuppression is a manually suppressed recipient in one environment.
type EmailSuppression struct {
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// EmailSuppressionChange preserves the order and validity of a batch input.
type EmailSuppressionChange struct {
	Email string
	Valid bool
}

func suppressionAddress(value string) (email, key string, valid bool) {
	if len(value) == 0 || len(value) > 254 {
		return "", "", false
	}
	addresses, err := mailaddress.ParseRecipientFields([]string{value})
	if err != nil || len(addresses) != 1 {
		return "", "", false
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Name != "" {
		return "", "", false
	}
	email = mailaddress.Spec(parsed.Address)
	if len(email) > 254 {
		return "", "", false
	}
	return email, mailaddress.Key(parsed.Address), true
}

// ListEmailSuppressions returns a bounded list from the specified environment.
// Callers must authorize reads and recheck their identity before responding.
func ListEmailSuppressions(ctx context.Context, environmentID string) ([]EmailSuppression, error) {
	return ListEmailStreamSuppressions(ctx, environmentID, DefaultEmailStream)
}

// ListEmailStreamSuppressions reads one stream's bounded local recipient list.
func ListEmailStreamSuppressions(ctx context.Context, environmentID, streamID string) ([]EmailSuppression, error) {
	if !config.WorkspaceEnabled() || sqlDriver != "sqlite" || db == nil {
		return nil, ErrEmailSuppressionsUnavailable
	}
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	if !ValidEmailStreamID(streamID) {
		return nil, ErrEmailStreamNotFound
	}
	if streamID != DefaultEmailStream {
		if _, err := GetEmailStream(ctx, environmentID, streamID); err != nil {
			return nil, err
		}
	}
	table, where, args := emailSuppressionScope(environmentID, streamID)
	query := `SELECT Email, Created FROM ` + tenant(table) + ` WHERE ` + where + ` ORDER BY AddressKey LIMIT ?`
	rows, err := db.QueryContext(ctx, query, append(args, MaxEmailSuppressionsPerEnvironment)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []EmailSuppression{}
	for rows.Next() {
		var item EmailSuppression
		var created int64
		if err := rows.Scan(&item.Email, &created); err != nil {
			return nil, err
		}
		item.CreatedAt = time.UnixMilli(created).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// ChangeEmailSuppressions atomically adds or removes valid recipients, while
// reporting invalid entries individually. Adds and removals are idempotent.
func ChangeEmailSuppressions(ctx context.Context, environmentID string, emails []string, remove bool) ([]EmailSuppressionChange, error) {
	return ChangeEmailStreamSuppressions(ctx, environmentID, DefaultEmailStream, emails, remove)
}

// ChangeEmailStreamSuppressions modifies only the selected local stream list.
func ChangeEmailStreamSuppressions(ctx context.Context, environmentID, streamID string, emails []string, remove bool) ([]EmailSuppressionChange, error) {
	if !config.WorkspaceEnabled() || sqlDriver != "sqlite" || db == nil {
		return nil, ErrEmailSuppressionsUnavailable
	}
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	if !ValidEmailStreamID(streamID) {
		return nil, ErrEmailStreamNotFound
	}
	if len(emails) > MaxEmailSuppressionChanges {
		return nil, ErrInvalidEmailSuppressionChanges
	}
	results := make([]EmailSuppressionChange, len(emails))
	keys := make([]string, len(emails))
	for i, input := range emails {
		email, key, valid := suppressionAddress(input)
		if !valid {
			results[i] = EmailSuppressionChange{Email: input}
			continue
		}
		results[i], keys[i] = EmailSuppressionChange{Email: email, Valid: true}, key
	}
	table, where, args := emailSuppressionScope(environmentID, streamID)
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		// Acquire the write lock even for empty, invalid, and idempotent batches.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant(table)+` WHERE 0`); err != nil {
			return err
		}
		if err := checkEnvironmentWriter(ctx, tx, environmentID); err != nil {
			return err
		}
		if streamID != DefaultEmailStream {
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("email_streams")+` WHERE EnvironmentID = ? AND ID = ?)`, environmentID, streamID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrEmailStreamNotFound
			}
		}
		var total int
		if !remove {
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tenant(table)+` WHERE `+where, args...).Scan(&total); err != nil {
				return err
			}
		}
		for i, change := range results {
			if !change.Valid {
				continue
			}
			if remove {
				if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant(table)+` WHERE `+where+` AND AddressKey = ?`, append(append([]any(nil), args...), keys[i])...); err != nil {
					return err
				}
				continue
			}
			var query string
			var insertArgs []any
			if streamID == DefaultEmailStream {
				query = `INSERT INTO ` + tenant(table) + ` (EnvironmentID, AddressKey, Email, Created) VALUES (?, ?, ?, ?) ON CONFLICT(EnvironmentID, AddressKey) DO NOTHING`
				insertArgs = []any{environmentID, keys[i], change.Email, time.Now().UnixMilli()}
			} else {
				query = `INSERT INTO ` + tenant(table) + ` (EnvironmentID, StreamID, AddressKey, Email, Created) VALUES (?, ?, ?, ?, ?) ON CONFLICT(EnvironmentID, StreamID, AddressKey) DO NOTHING`
				insertArgs = []any{environmentID, streamID, keys[i], change.Email, time.Now().UnixMilli()}
			}
			result, err := tx.ExecContext(ctx, query, insertArgs...)
			if err != nil {
				return err
			}
			inserted, err := result.RowsAffected()
			if err != nil {
				return err
			}
			total += int(inserted)
			if total > MaxEmailSuppressionsPerEnvironment {
				// Do not expose environment capacity after a trigger revokes access.
				if err := checkEnvironmentWriter(ctx, tx, environmentID); err != nil {
					return err
				}
				return ErrEmailSuppressionLimit
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

func emailSuppressionScope(environmentID, streamID string) (string, string, []any) {
	if streamID == DefaultEmailStream {
		return "email_suppressions", "EnvironmentID = ?", []any{environmentID}
	}
	return "email_stream_suppressions", "EnvironmentID = ? AND StreamID = ?", []any{environmentID, streamID}
}
