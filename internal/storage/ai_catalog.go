package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/websession"
)

const managedAICatalogKey = "ManagedAIProvidersV1"

var (
	ErrAISettingsAccess  = errors.New("active workspace administrator required")
	ErrInvalidAISettings = errors.New("invalid managed AI settings")
)

// LoadManagedAICatalog returns the saved document, never resolved credential values.
func LoadManagedAICatalog(ctx context.Context) (string, bool, error) {
	var value string
	var size int
	err := db.QueryRowContext(ctx, `SELECT length(CAST(Value AS BLOB)), CASE WHEN length(CAST(Value AS BLOB)) <= ? THEN Value ELSE '' END FROM `+tenant("settings")+` WHERE Key = ?`, ai.MaxCatalogBytes, managedAICatalogKey).Scan(&size, &value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err == nil && size > ai.MaxCatalogBytes {
		return "", true, ErrInvalidAISettings
	}
	return value, err == nil, err
}

// CompareAndSwapManagedAICatalog serializes edits and verifies the administrator in the same transaction.
func CompareAndSwapManagedAICatalog(ctx context.Context, principal websession.Principal, previous string, present bool, next string) (bool, error) {
	if !principal.Admin {
		return false, ErrAISettingsAccess
	}
	if len(next) > ai.MaxCatalogBytes {
		return false, ErrInvalidAISettings
	}
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		if lifetime.Err() != nil {
			return false, ErrAISettingsAccess
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	switch principal.Issuer {
	case websession.LocalIssuer:
		if !config.LocalAuth || !localUserActive(ctx, tx, principal) {
			return false, ErrAISettingsAccess
		}
	case websession.OpenIssuer:
		if !config.OpenWorkspace {
			return false, ErrAISettingsAccess
		}
	default:
		return false, ErrAISettingsAccess
	}
	var result sql.Result
	if present {
		result, err = tx.ExecContext(ctx, `UPDATE `+tenant("settings")+` SET Value = ? WHERE Key = ? AND Value = ?`, next, managedAICatalogKey, previous)
	} else {
		result, err = tx.ExecContext(ctx, `INSERT INTO `+tenant("settings")+` (Key, Value) VALUES (?, ?) ON CONFLICT(Key) DO NOTHING`, managedAICatalogKey, next)
	}
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
