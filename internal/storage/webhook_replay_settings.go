package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/websession"
)

const managedWebhookReplayPolicyPrefix = "ManagedWebhookReplayPolicyV1:"

// ErrInvalidWebhookReplaySettings marks an oversized or invalid stored policy.
var ErrInvalidWebhookReplaySettings = errors.New("invalid managed webhook replay settings")

// LoadManagedWebhookReplayPolicy reads only one environment's bounded policy.
func LoadManagedWebhookReplayPolicy(ctx context.Context, environmentID string) (string, bool, error) {
	if environmentID == "" || len(environmentID) > 128 {
		return "", false, ErrEnvironmentNotFound
	}
	return loadManagedSetting(ctx, managedWebhookReplayPolicyPrefix+environmentID, callbackpolicy.MaxPolicyBytes, ErrInvalidWebhookReplaySettings)
}

// CompareAndSwapManagedWebhookReplayPolicy checks the environment and administrator in one transaction.
func CompareAndSwapManagedWebhookReplayPolicy(ctx context.Context, principal websession.Principal, environmentID, previous string, present bool, next string) (bool, error) {
	if environmentID == "" || len(environmentID) > 128 {
		return false, ErrEnvironmentNotFound
	}
	if len(next) > callbackpolicy.MaxPolicyBytes {
		return false, ErrInvalidWebhookReplaySettings
	}
	var updated bool
	err := withManagedSettingsWrite(ctx, principal, func(ctx context.Context, tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrEnvironmentNotFound
		}
		var err error
		updated, err = compareAndSwapSetting(ctx, tx, managedWebhookReplayPolicyPrefix+environmentID, previous, present, next)
		return err
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}
