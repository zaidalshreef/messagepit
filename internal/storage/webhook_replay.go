package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	// MaxWebhookBodyBytes bounds captured and replayed request bodies.
	MaxWebhookBodyBytes = 10 << 20
	// MaxWebhookReplayHeaderBytes bounds stored headers read for a replay.
	MaxWebhookReplayHeaderBytes = 64 << 10
)

var ErrWebhookReplayTooLarge = errors.New("captured webhook exceeds replay limits")

// WebhookReplayData contains only the stored request fields needed for replay.
type WebhookReplayData struct {
	Method, ContentType, Headers string
	Body                         []byte
}

// ReadWebhookReplayContext bounds data before it is returned by the database.
func ReadWebhookReplayContext(ctx context.Context, id string) (WebhookReplayData, error) {
	var result WebhookReplayData
	var method, contentType, headers sql.NullString
	var declared, bodyBytes, headerBytes int64
	query := fmt.Sprintf(`SELECT
		CASE WHEN length(CAST(Method AS BLOB)) <= 256 THEN Method END,
		CASE WHEN length(CAST(ContentType AS BLOB)) <= 8192 THEN ContentType END,
		BodySize, COALESCE(length(CAST(Body AS BLOB)), 0),
		CASE WHEN COALESCE(length(CAST(Body AS BLOB)), 0) <= ? THEN COALESCE(Body, X'') END,
		length(CAST(Headers AS BLOB)),
		CASE WHEN length(CAST(Headers AS BLOB)) <= ? THEN Headers END
		FROM %s WHERE ID = ?`, tenant("webhook_requests"))
	err := db.QueryRowContext(ctx, query, MaxWebhookBodyBytes, MaxWebhookReplayHeaderBytes, id).Scan(
		&method, &contentType, &declared, &bodyBytes, &result.Body, &headerBytes, &headers,
	)
	if err != nil {
		return WebhookReplayData{}, preferContextError(ctx, err)
	}
	if bodyBytes > MaxWebhookBodyBytes || headerBytes > MaxWebhookReplayHeaderBytes || !method.Valid || !contentType.Valid {
		return WebhookReplayData{}, ErrWebhookReplayTooLarge
	}
	if !headers.Valid || declared < 0 || declared != bodyBytes || int64(len(result.Body)) != bodyBytes {
		return WebhookReplayData{}, unreadableCapture("webhook")
	}
	if err := ctx.Err(); err != nil {
		return WebhookReplayData{}, err
	}
	result.Method, result.ContentType, result.Headers = method.String, contentType.String, headers.String
	return result, nil
}
