package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/coreydaley/messagepit/internal/websession"
)

const MaxSMSQueueSeconds = 36000

var ErrInvalidSMSQueueSettings = errors.New("invalid managed SMS queue settings")

type SMSQueueSettings struct {
	HoldSeconds            int `json:"hold_seconds"`
	DefaultValiditySeconds int `json:"default_validity_seconds"`
}

func (settings SMSQueueSettings) valid() bool {
	return settings.HoldSeconds >= 0 && settings.HoldSeconds <= MaxSMSQueueSeconds && settings.DefaultValiditySeconds >= 0 && settings.DefaultValiditySeconds <= MaxSMSQueueSeconds
}

func smsQueueSettingsKey(environmentID string) (string, error) {
	if environmentID == "" || len(environmentID) > 128 {
		return "", ErrEnvironmentNotFound
	}
	return "ManagedSMSQueueSettingsV1:" + environmentID, nil
}

// LoadManagedSMSQueueSettings reads one environment's bounded setting and revision source.
func LoadManagedSMSQueueSettings(ctx context.Context, environmentID string) (SMSQueueSettings, string, bool, error) {
	var settings SMSQueueSettings
	key, err := smsQueueSettingsKey(environmentID)
	if err != nil {
		return settings, "", false, err
	}
	value, present, err := loadManagedSetting(ctx, key, 128, ErrInvalidSMSQueueSettings)
	if err != nil || !present {
		return settings, value, present, err
	}
	if json.Unmarshal([]byte(value), &settings) != nil || !settings.valid() {
		return SMSQueueSettings{}, value, true, ErrInvalidSMSQueueSettings
	}
	canonical, _ := json.Marshal(settings)
	if string(canonical) != value {
		return SMSQueueSettings{}, value, true, ErrInvalidSMSQueueSettings
	}
	return settings, value, true, nil
}

// CompareAndSwapManagedSMSQueueSettings checks administrator and environment in the write transaction.
func CompareAndSwapManagedSMSQueueSettings(ctx context.Context, principal websession.Principal, environmentID, previous string, present bool, settings SMSQueueSettings) (bool, error) {
	key, err := smsQueueSettingsKey(environmentID)
	if err != nil {
		return false, err
	}
	if !settings.valid() {
		return false, ErrInvalidSMSQueueSettings
	}
	encoded, _ := json.Marshal(settings)
	var updated bool
	err = withManagedSettingsWrite(ctx, principal, func(ctx context.Context, tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return ErrEnvironmentNotFound
		}
		var err error
		updated, err = compareAndSwapSetting(ctx, tx, key, previous, present, string(encoded))
		return err
	})
	return updated, err
}
