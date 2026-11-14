// Package receiverpolicy loads operator or workspace-managed receiver approvals.
package receiverpolicy

import (
	"context"

	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/storage"
)

// Load gives an explicitly configured operator file precedence over managed settings.
func Load(ctx context.Context, kind storage.ReceiverPolicyKind, operatorFile, environmentID string) (callbackpolicy.Policy, bool, error) {
	if operatorFile != "" {
		policy, err := callbackpolicy.Load(operatorFile)
		return policy, true, err
	}
	document, present, err := storage.LoadManagedReceiverPolicy(ctx, kind, environmentID)
	if err != nil || !present {
		return callbackpolicy.Policy{}, present, err
	}
	policy, err := callbackpolicy.Parse([]byte(document))
	return policy, true, err
}
