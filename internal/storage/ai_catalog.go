package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/websession"
)

const managedAICatalogKey = "ManagedAIProvidersV1"

var (
	ErrAISettingsAccess  = ErrManagedSettingsAccess
	ErrInvalidAISettings = errors.New("invalid managed AI settings")
)

// LoadManagedAICatalog returns the saved document, never resolved credential values.
func LoadManagedAICatalog(ctx context.Context) (string, bool, error) {
	return loadManagedSetting(ctx, managedAICatalogKey, ai.MaxCatalogBytes, ErrInvalidAISettings)
}

// CompareAndSwapManagedAICatalog serializes edits and verifies the administrator in the same transaction.
func CompareAndSwapManagedAICatalog(ctx context.Context, principal websession.Principal, previous string, present bool, next string) (bool, error) {
	if !principal.Admin {
		return false, ErrAISettingsAccess
	}
	if len(next) > ai.MaxCatalogBytes {
		return false, ErrInvalidAISettings
	}
	var updated bool
	err := withManagedSettingsWrite(ctx, principal, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		updated, err = compareAndSwapSetting(ctx, tx, managedAICatalogKey, previous, present, next)
		return err
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}
