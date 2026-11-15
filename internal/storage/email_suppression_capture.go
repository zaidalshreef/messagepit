package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// EmailCaptureSuppressionResult describes one input message, in input order.
// Suppressed messages are not captured and therefore have no ID.
type EmailCaptureSuppressionResult struct {
	ID         string
	Suppressed bool
}

// StoreEmailCapturesInEnvironmentWithSuppressions applies local suppressions
// to open-workspace captures. Any listed recipient rejects the whole message.
func StoreEmailCapturesInEnvironmentWithSuppressions(ctx context.Context, environmentID string, captures []EmailCapture, username *string) ([]EmailCaptureSuppressionResult, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return storeEmailBatchWithSuppressions(ctx, environmentID, "", captures, username)
}

// StoreServiceEmailCapturesWithSuppressions applies the same policy and rechecks
// the scoped service token in the transaction, even if every item is rejected.
func StoreServiceEmailCapturesWithSuppressions(ctx context.Context, token ServiceToken, captures []EmailCapture, username *string) ([]EmailCaptureSuppressionResult, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return nil, ErrInvalidToken
	}
	return storeEmailBatchWithSuppressions(ctx, token.EnvironmentID, token.ID, captures, username)
}

func storeEmailBatchWithSuppressions(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string) ([]EmailCaptureSuppressionResult, error) {
	if !config.WorkspaceEnabled() || sqlDriver != "sqlite" || db == nil {
		return nil, ErrEmailSuppressionsUnavailable
	}
	prepared, err := prepareEmailBatch(ctx, environmentID, captures, username)
	if err != nil {
		return nil, err
	}
	// These wrappers require an explicit envelope so no blind recipient can be
	// silently omitted while checking the suppression list.
	keys := make([][]string, len(prepared))
	for i, message := range prepared {
		if message.callbackSource == nil || len(message.callbackSource.recipients) == 0 {
			return nil, errors.New("missing capture recipients")
		}
		source := message.callbackSource
		recipients, err := emailCallbackRecipients(source.metadata, source.recipients, source.raw)
		if err != nil || len(recipients) == 0 {
			return nil, errors.New("invalid capture recipients")
		}
		for _, recipient := range recipients {
			parsed, err := mail.ParseAddress(recipient)
			if err != nil || parsed.Name != "" {
				return nil, errors.New("invalid capture recipients")
			}
			keys[i] = append(keys[i], mailaddress.Key(parsed.Address))
		}
	}
	// Policy loading may use the database's single connection. Its error only
	// matters if at least one capture is accepted after suppression checks.
	callbackSetup, callbackErr := loadEmailCallbackSetup(ctx, environmentID)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_suppressions")+` WHERE 0`); err != nil {
		return nil, err
	}
	if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
		return nil, err
	}
	results := make([]EmailCaptureSuppressionResult, len(prepared))
	accepted := make([]*preparedEmail, 0, len(prepared))
	known := make(map[string]bool)
	checked := make(map[string]bool)
	for i, message := range prepared {
		for _, key := range keys[i] {
			if !checked[key] {
				query := `SELECT EXISTS(SELECT 1 FROM ` + tenant("email_suppressions") + ` WHERE EnvironmentID = ? AND AddressKey = ?)`
				var suppressed bool
				if err := tx.QueryRowContext(ctx, query, environmentID, key).Scan(&suppressed); err != nil {
					return nil, err
				}
				known[key] = suppressed
				checked[key] = true
			}
			if known[key] {
				results[i].Suppressed = true
				break
			}
		}
		if !results[i].Suppressed {
			results[i].ID = message.id
			accepted = append(accepted, message)
		}
	}
	if len(accepted) > 0 {
		if callbackErr != nil {
			return nil, callbackErr
		}
		if err := prepareEmailCallbackJobsFromSetup(ctx, callbackSetup, accepted); err != nil {
			return nil, err
		}
		for _, message := range accepted {
			if err := insertPreparedEmail(ctx, tx, environmentID, message); err != nil {
				return nil, err
			}
		}
	}
	if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, message := range accepted {
		scopedevents.NotifyCapture(environmentID, "email", message.id)
	}
	return results, nil
}

func checkSuppressionCaptureScope(ctx context.Context, tx *sql.Tx, environmentID, tokenID string) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrEnvironmentNotFound
	}
	return checkCaptureToken(ctx, tx, environmentID, tokenID)
}
