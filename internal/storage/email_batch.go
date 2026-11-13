package storage

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const (
	MaxEmailBatchMessages = 1000
	MaxEmailBatchBytes    = 32 << 20
)

var ErrEmailBatchTooLarge = errors.New("email batch exceeds capture limits")

// EmailCapture keeps blind envelope recipients separate from the raw MIME.
type EmailCapture struct {
	Body        []byte
	BlindCopies []mail.Address
}

// EmailCaptureWeight bounds raw data and expanded blind-recipient metadata.
func EmailCaptureWeight(capture EmailCapture) int {
	if len(capture.BlindCopies) == 0 {
		return len(capture.Body)
	}
	encoded, _ := json.Marshal(capture.BlindCopies) // mail.Address contains only strings.
	return len(capture.Body) + 2*len(encoded)
}

func capturesFromBodies(bodies [][]byte) []EmailCapture {
	captures := make([]EmailCapture, len(bodies))
	for i, body := range bodies {
		captures[i].Body = body
	}
	return captures
}

// StoreEmailBatchInEnvironment commits every scoped email or none of them.
func StoreEmailBatchInEnvironment(ctx context.Context, environmentID string, bodies [][]byte, username *string) ([]string, error) {
	return StoreEmailCapturesInEnvironment(ctx, environmentID, capturesFromBodies(bodies), username)
}

// StoreEmailCapturesInEnvironment atomically saves raw messages and envelope data.
func StoreEmailCapturesInEnvironment(ctx context.Context, environmentID string, captures []EmailCapture, username *string) ([]string, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return storeEmailBatch(ctx, environmentID, "", captures, username)
}

// StoreServiceEmailBatch rechecks a previously authenticated service identity
// in the same transaction as the entire scoped batch.
func StoreServiceEmailBatch(ctx context.Context, token ServiceToken, bodies [][]byte, username *string) ([]string, error) {
	return StoreServiceEmailCaptures(ctx, token, capturesFromBodies(bodies), username)
}

// StoreServiceEmailCaptures rechecks the scoped token in the capture transaction.
func StoreServiceEmailCaptures(ctx context.Context, token ServiceToken, captures []EmailCapture, username *string) ([]string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return nil, ErrInvalidToken
	}
	return storeEmailBatch(ctx, token.EnvironmentID, token.ID, captures, username)
}

func storeEmailBatch(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string) ([]string, error) {
	if sqlDriver == "rqlite" {
		return nil, errors.New("scoped capture requires transactional SQLite")
	}
	if len(captures) == 0 {
		return nil, errors.New("at least one email is required")
	}
	if len(captures) > MaxEmailBatchMessages {
		return nil, ErrEmailBatchTooLarge
	}
	total := 0
	for _, capture := range captures {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		weight := EmailCaptureWeight(capture)
		if weight > MaxEmailBatchBytes-total {
			return nil, ErrEmailBatchTooLarge
		}
		total += weight
	}

	prepared := make([]*preparedEmail, 0, len(captures))
	for i := range captures {
		message, err := prepareEmail(ctx, environmentID, &captures[i].Body, username, captures[i].BlindCopies)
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
