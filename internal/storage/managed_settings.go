package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

// ErrManagedSettingsAccess means a current workspace administrator is required.
var ErrManagedSettingsAccess = errors.New("active workspace administrator required")

func loadManagedSetting(ctx context.Context, key string, limit int, invalid error) (string, bool, error) {
	var value string
	var size int
	err := db.QueryRowContext(ctx, `SELECT length(CAST(Value AS BLOB)), CASE WHEN length(CAST(Value AS BLOB)) <= ? THEN Value ELSE '' END FROM `+tenant("settings")+` WHERE Key = ?`, limit, key).Scan(&size, &value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err == nil && size > limit {
		return "", true, invalid
	}
	return value, err == nil, err
}

// withManagedSettingsWrite verifies the administrator within the write transaction.
func withManagedSettingsWrite(ctx context.Context, principal websession.Principal, write func(context.Context, *sql.Tx) error) error {
	if !principal.Admin {
		return ErrManagedSettingsAccess
	}
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		if lifetime.Err() != nil {
			return ErrManagedSettingsAccess
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch principal.Issuer {
	case websession.LocalIssuer:
		if !config.LocalAuth || !localUserActive(ctx, tx, principal) {
			return ErrManagedSettingsAccess
		}
	case websession.OpenIssuer:
		if !config.OpenWorkspace {
			return ErrManagedSettingsAccess
		}
	default:
		return ErrManagedSettingsAccess
	}
	if err := write(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func compareAndSwapSetting(ctx context.Context, tx *sql.Tx, key, previous string, present bool, next string) (bool, error) {
	var result sql.Result
	var err error
	if present {
		result, err = tx.ExecContext(ctx, `UPDATE `+tenant("settings")+` SET Value = ? WHERE Key = ? AND Value = ?`, next, key, previous)
	} else {
		result, err = tx.ExecContext(ctx, `INSERT INTO `+tenant("settings")+` (Key, Value) VALUES (?, ?) ON CONFLICT(Key) DO NOTHING`, key, next)
	}
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
