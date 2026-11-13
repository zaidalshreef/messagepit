package storage

import (
	"context"
	"errors"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const (
	MaxEmailBatchMessages = 1000
	MaxEmailBatchBytes    = 32 << 20
)

var ErrEmailBatchTooLarge = errors.New("email batch exceeds capture limits")

// StoreEmailBatchInEnvironment commits every scoped email or none of them.
func StoreEmailBatchInEnvironment(ctx context.Context, environmentID string, bodies [][]byte, username *string) ([]string, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return storeEmailBatch(ctx, environmentID, "", bodies, username)
}

// StoreServiceEmailBatch rechecks a previously authenticated service identity
// in the same transaction as the entire scoped batch.
func StoreServiceEmailBatch(ctx context.Context, token ServiceToken, bodies [][]byte, username *string) ([]string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return nil, ErrInvalidToken
	}
	return storeEmailBatch(ctx, token.EnvironmentID, token.ID, bodies, username)
}

func storeEmailBatch(ctx context.Context, environmentID, tokenID string, bodies [][]byte, username *string) ([]string, error) {
	if sqlDriver == "rqlite" {
		return nil, errors.New("scoped capture requires transactional SQLite")
	}
	if len(bodies) == 0 {
		return nil, errors.New("at least one email is required")
	}
	if len(bodies) > MaxEmailBatchMessages {
		return nil, ErrEmailBatchTooLarge
	}
	total := 0
	for _, body := range bodies {
		if len(body) > MaxEmailBatchBytes-total {
			return nil, ErrEmailBatchTooLarge
		}
		total += len(body)
	}

	prepared := make([]*preparedEmail, 0, len(bodies))
	for i := range bodies {
		message, err := prepareEmail(ctx, environmentID, &bodies[i], username)
		if err != nil {
			return nil, err
		}
		if message == nil {
			return nil, errors.New("unable to prepare scoped email")
		}
		prepared = append(prepared, message)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, message := range prepared {
		if err := insertPreparedEmail(ctx, tx, environmentID, message); err != nil {
			return nil, err
		}
	}
	if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(prepared))
	for _, message := range prepared {
		ids = append(ids, message.id)
		scopedevents.NotifyCapture(environmentID, "email", message.id)
	}
	return ids, nil
}
