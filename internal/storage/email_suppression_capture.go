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
	ID                string
	Suppressed        bool
	StreamUnavailable bool
}

// ErrEmailRecipientSuppressed means at least one recipient in the submitted
// envelope is on the environment's local suppression list.
var ErrEmailRecipientSuppressed = errors.New("email recipient is suppressed")

type emailSuppressionMode uint8

const (
	emailSuppressionPerMessage emailSuppressionMode = iota
	emailSuppressionWholeBatch
	emailSuppressionSingle
)

// StoreEmailCapturesInEnvironmentWithSuppressions applies local suppressions
// to open-workspace captures. Any listed recipient rejects the whole message.
func StoreEmailCapturesInEnvironmentWithSuppressions(ctx context.Context, environmentID string, captures []EmailCapture, username *string) ([]EmailCaptureSuppressionResult, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return storeEmailBatchWithSuppressions(ctx, environmentID, "", captures, username, emailSuppressionPerMessage)
}

// StoreServiceEmailCapturesWithSuppressions applies the same policy and rechecks
// the scoped service token in the transaction, even if every item is rejected.
func StoreServiceEmailCapturesWithSuppressions(ctx context.Context, token ServiceToken, captures []EmailCapture, username *string) ([]EmailCaptureSuppressionResult, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return nil, ErrInvalidToken
	}
	return storeEmailBatchWithSuppressions(ctx, token.EnvironmentID, token.ID, captures, username, emailSuppressionPerMessage)
}

// StoreEmailCapturesRejectingSuppressions rejects the entire capture batch if
// any recipient in any explicit envelope is locally suppressed.
func StoreEmailCapturesRejectingSuppressions(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string) error {
	if err := validateSuppressionWriteScope(environmentID, tokenID); err != nil {
		return err
	}
	_, err := storeEmailBatchWithSuppressions(ctx, environmentID, tokenID, captures, username, emailSuppressionWholeBatch)
	return err
}

// StoreEmailCaptureRejectingSuppressions stores one SMTP capture and returns
// its ID, or rejects it when any explicit envelope recipient is suppressed.
func StoreEmailCaptureRejectingSuppressions(ctx context.Context, environmentID, tokenID string, capture EmailCapture, username *string) (string, error) {
	if err := validateSuppressionWriteScope(environmentID, tokenID); err != nil {
		return "", err
	}
	results, err := storeEmailBatchWithSuppressions(ctx, environmentID, tokenID, []EmailCapture{capture}, username, emailSuppressionSingle)
	if err != nil {
		return "", err
	}
	if len(results) != 1 || results[0].ID == "" || results[0].Suppressed {
		return "", errors.New("invalid email capture result")
	}
	return results[0].ID, nil
}

func validateSuppressionWriteScope(environmentID, tokenID string) error {
	if !config.WorkspaceEnabled() || sqlDriver != "sqlite" || db == nil {
		return ErrEmailSuppressionsUnavailable
	}
	if environmentID == "" {
		return ErrEnvironmentNotFound
	}
	if !config.OpenWorkspace && tokenID == "" {
		return ErrInvalidToken
	}
	return nil
}

func storeEmailBatchWithSuppressions(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string, mode emailSuppressionMode) ([]EmailCaptureSuppressionResult, error) {
	if !config.WorkspaceEnabled() || sqlDriver != "sqlite" || db == nil {
		return nil, ErrEmailSuppressionsUnavailable
	}
	var prepared []*preparedEmail
	var keys [][]string
	var err error
	if mode == emailSuppressionSingle {
		if len(captures) != 1 {
			return nil, errors.New("one email is required")
		}
		message, prepareErr := prepareEmail(ctx, environmentID, captures[0], username)
		if prepareErr != nil {
			return nil, prepareErr
		}
		if message == nil {
			return nil, errors.New("unable to prepare scoped email")
		}
		prepared = []*preparedEmail{message}
		keys, err = emailSingleSuppressionKeys(captures[0])
	} else {
		prepared, err = prepareEmailBatch(ctx, environmentID, captures, username)
		if err == nil {
			keys, err = emailSuppressionKeys(captures)
		}
	}
	if err != nil {
		return nil, err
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
	streams := make([]string, len(captures))
	available := make(map[string]bool)
	checked := make(map[string]bool)
	for i, capture := range captures {
		stream := capture.EmailStream
		if stream == "" {
			stream = DefaultEmailStream
		}
		streams[i] = stream
		if !checked[stream] {
			var availableValue bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("email_streams")+` WHERE EnvironmentID = ? AND ID = ? AND Archived = 0)`, environmentID, stream).Scan(&availableValue); err != nil {
				return nil, err
			}
			available[stream], checked[stream] = availableValue, true
		}
	}
	suppressed, err := emailSuppressedStreamCaptures(ctx, tx, environmentID, keys, streams)
	if err != nil {
		return nil, err
	}
	results := make([]EmailCaptureSuppressionResult, len(prepared))
	accepted := make([]*preparedEmail, 0, len(prepared))
	for i, message := range prepared {
		if !available[streams[i]] {
			if mode != emailSuppressionPerMessage {
				if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
					return nil, err
				}
				return nil, ErrEmailStreamNotFound
			}
			results[i].StreamUnavailable = true
			continue
		}
		if suppressed[i] {
			if mode != emailSuppressionPerMessage {
				if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
					return nil, err
				}
				return nil, ErrEmailRecipientSuppressed
			}
			results[i].Suppressed = true
		}
		if !results[i].Suppressed {
			results[i].ID = message.id
			accepted = append(accepted, message)
		}
	}
	if len(accepted) > 0 {
		if callbackErr != nil {
			if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
				return nil, err
			}
			return nil, callbackErr
		}
		if err := prepareEmailCallbackJobsFromSetup(ctx, callbackSetup, accepted); err != nil {
			if authErr := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); authErr != nil {
				return nil, authErr
			}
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

// These checks use the explicit envelope, including any blind copies; MIME
// headers alone cannot establish the actual recipients of a provider request.
func emailSuppressionKeys(captures []EmailCapture) ([][]string, error) {
	return emailSuppressionKeysWithLimit(captures, true)
}

// Ordinary single SMTP captures and scheduled entries can carry more than a
// callback batch's recipient limit when no callback is configured. Validate
// their envelope in bounded chunks without changing the callback limit.
func emailSingleSuppressionKeys(capture EmailCapture) ([][]string, error) {
	return emailSuppressionKeysWithLimit([]EmailCapture{capture}, false)
}

func emailSuppressionKeysWithLimit(captures []EmailCapture, enforceLimit bool) ([][]string, error) {
	keys := make([][]string, len(captures))
	for i, capture := range captures {
		if len(capture.CallbackRecipients) == 0 {
			return nil, errors.New("missing capture recipients")
		}
		if enforceLimit && len(capture.CallbackRecipients) > MaxEmailBatchMessages {
			return nil, errors.New("invalid capture recipients")
		}
		for start := 0; start < len(capture.CallbackRecipients); {
			end := min(start+MaxEmailBatchMessages, len(capture.CallbackRecipients))
			recipients, err := emailCallbackRecipients(Metadata{}, capture.CallbackRecipients[start:end], nil)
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
			start = end
		}
	}
	return keys, nil
}

// emailSuppressedCaptures must run after acquiring the SQLite write lock.
func emailSuppressedCaptures(ctx context.Context, tx *sql.Tx, environmentID string, keys [][]string) ([]bool, error) {
	return emailSuppressedStreamCaptures(ctx, tx, environmentID, keys, nil)
}

func emailSuppressedStreamCaptures(ctx context.Context, tx *sql.Tx, environmentID string, keys [][]string, streams []string) ([]bool, error) {
	results := make([]bool, len(keys))
	known := make(map[string]bool)
	for i, group := range keys {
		stream := DefaultEmailStream
		if len(streams) > 0 {
			stream = streams[i]
		}
		table, predicate, args := emailSuppressionScope(environmentID, stream)
		query := `SELECT EXISTS(SELECT 1 FROM ` + tenant(table) + ` WHERE ` + predicate + ` AND AddressKey = ?)`
		for _, key := range group {
			cacheKey := stream + "\x00" + key
			suppressed, checked := known[cacheKey]
			if !checked {
				queryArgs := append(append([]any(nil), args...), key)
				if err := tx.QueryRowContext(ctx, query, queryArgs...).Scan(&suppressed); err != nil {
					return nil, err
				}
				known[cacheKey] = suppressed
			}
			if suppressed {
				results[i] = true
				break
			}
		}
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
