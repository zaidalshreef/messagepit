package storage

import (
	"context"
	"errors"
	"strings"
)

var webhookCredentialHeaders = []string{"authorization", "cookie", "proxy-authorization"}

var ErrWebhookHeadersTooLarge = errors.New("captured webhook headers exceed the check limit")

// IsWebhookCredentialHeader reports a header excluded from scoped access.
func IsWebhookCredentialHeader(name string) bool {
	for _, credential := range webhookCredentialHeaders {
		if strings.EqualFold(name, credential) {
			return true
		}
	}
	return false
}

// RedactWebhookCredentialHeaders removes credential-bearing fields in place.
func RedactWebhookCredentialHeaders(headers map[string][]string) {
	for name := range headers {
		if IsWebhookCredentialHeader(name) {
			delete(headers, name)
		}
	}
}

// ReadWebhookHeadersJSONContext reads only bounded stored header metadata.
// The caller must validate and restrict this data before exposing any result.
func ReadWebhookHeadersJSONContext(ctx context.Context, id string, maxBytes int) ([]byte, error) {
	if maxBytes < 1 {
		return nil, ErrWebhookHeadersTooLarge
	}
	var size int64
	var value string
	err := db.QueryRowContext(ctx, `SELECT length(CAST(Headers AS BLOB)), CASE WHEN length(CAST(Headers AS BLOB)) <= ? THEN Headers ELSE '' END FROM `+tenant("webhook_requests")+` WHERE ID = ?`, maxBytes, id).Scan(&size, &value)
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	if size > int64(maxBytes) {
		return nil, ErrWebhookHeadersTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []byte(value), nil
}

// scopedWebhookHeaderSearch searches only permitted header names and values.
func scopedWebhookHeaderSearch(pattern string) (string, []any) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(webhookCredentialHeaders)), ",")
	predicate := `(json_type(m.Headers) = 'object' AND EXISTS (
		SELECT 1 FROM json_each(m.Headers) AS header
		WHERE lower(header.key) NOT IN (` + placeholders + `)
		AND (header.key LIKE ? ESCAPE '\' OR (json_type(header.value) = 'array' AND EXISTS (
			SELECT 1 FROM json_each(header.value) AS header_value WHERE header_value.value LIKE ? ESCAPE '\'
		)))
	))`
	args := make([]any, 0, len(webhookCredentialHeaders)+2)
	for _, name := range webhookCredentialHeaders {
		args = append(args, name)
	}
	return predicate, append(args, pattern, pattern)
}
