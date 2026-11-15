package storage

import (
	"context"
	"errors"
)

// ErrWebhookAssertionBody means a stored webhook body exceeds the check limit
// or its stored byte count is inconsistent.
var ErrWebhookAssertionBody = errors.New("captured webhook body is not supported for this check")

// ReadWebhookAssertionBodyContext reads only a bounded webhook body. Scoped
// record authorization must be checked by the caller before and after this read.
func ReadWebhookAssertionBodyContext(ctx context.Context, id string, maxBytes int) ([]byte, error) {
	if maxBytes < 1 {
		return nil, ErrWebhookAssertionBody
	}
	var declared, size int64
	var kind string
	var body []byte
	err := db.QueryRowContext(ctx, `SELECT BodySize, COALESCE(length(CAST(Body AS BLOB)), 0), typeof(Body), CASE WHEN COALESCE(length(CAST(Body AS BLOB)), 0) <= ? THEN COALESCE(Body, X'') END FROM `+tenant("webhook_requests")+` WHERE ID = ?`, maxBytes, id).Scan(&declared, &size, &kind, &body)
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	if size > int64(maxBytes) || declared != size || int64(len(body)) != size || (kind != "blob" && kind != "text" && kind != "null") {
		return nil, ErrWebhookAssertionBody
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return body, nil
}
