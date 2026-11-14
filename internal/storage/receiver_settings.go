package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/websession"
)

// ReceiverPolicyKind keeps approvals for different outbound actions separate.
type ReceiverPolicyKind string

const (
	WebhookReplayPolicy ReceiverPolicyKind = "webhook-replay"
	IncomingEmailPolicy ReceiverPolicyKind = "incoming-email"
	IncomingSMSPolicy   ReceiverPolicyKind = "incoming-sms"
	SMSStatusPolicy     ReceiverPolicyKind = "sms-status"
	EmailEventPolicy    ReceiverPolicyKind = "email-event"
)

// ErrInvalidReceiverSettings marks an oversized or invalid stored policy.
var ErrInvalidReceiverSettings = errors.New("invalid managed receiver settings")

func managedReceiverPolicyKey(kind ReceiverPolicyKind, environmentID string) (string, error) {
	if environmentID == "" || len(environmentID) > 128 {
		return "", ErrEnvironmentNotFound
	}
	var prefix string
	switch kind {
	case WebhookReplayPolicy:
		prefix = "ManagedWebhookReplayPolicyV1:"
	case IncomingEmailPolicy:
		prefix = "ManagedIncomingEmailPolicyV1:"
	case IncomingSMSPolicy:
		prefix = "ManagedIncomingSMSPolicyV1:"
	case SMSStatusPolicy:
		prefix = "ManagedSMSStatusPolicyV1:"
	case EmailEventPolicy:
		prefix = "ManagedEmailEventPolicyV1:"
	default:
		return "", ErrInvalidReceiverSettings
	}
	return prefix + environmentID, nil
}

// LoadManagedReceiverPolicy reads one environment's bounded policy.
func LoadManagedReceiverPolicy(ctx context.Context, kind ReceiverPolicyKind, environmentID string) (string, bool, error) {
	key, err := managedReceiverPolicyKey(kind, environmentID)
	if err != nil {
		return "", false, err
	}
	return loadManagedSetting(ctx, key, callbackpolicy.MaxPolicyBytes, ErrInvalidReceiverSettings)
}

// LoadReceiverPolicy gives an operator file precedence over managed settings.
func LoadReceiverPolicy(ctx context.Context, kind ReceiverPolicyKind, operatorFile, environmentID string) (callbackpolicy.Policy, bool, error) {
	if operatorFile != "" {
		policy, err := callbackpolicy.Load(operatorFile)
		return policy, true, err
	}
	document, present, err := LoadManagedReceiverPolicy(ctx, kind, environmentID)
	if err != nil || !present {
		return callbackpolicy.Policy{}, present, err
	}
	policy, err := callbackpolicy.Parse([]byte(document))
	return policy, true, err
}

// CompareAndSwapManagedReceiverPolicy checks the environment and administrator in one transaction.
func CompareAndSwapManagedReceiverPolicy(ctx context.Context, principal websession.Principal, kind ReceiverPolicyKind, environmentID, previous string, present bool, next string) (bool, error) {
	key, err := managedReceiverPolicyKey(kind, environmentID)
	if err != nil {
		return false, err
	}
	if len(next) > callbackpolicy.MaxPolicyBytes {
		return false, ErrInvalidReceiverSettings
	}
	var updated bool
	err = withManagedSettingsWrite(ctx, principal, func(ctx context.Context, tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrEnvironmentNotFound
		}
		var err error
		updated, err = compareAndSwapSetting(ctx, tx, key, previous, present, next)
		return err
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}
