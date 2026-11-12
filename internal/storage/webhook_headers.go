package storage

import "strings"

var webhookCredentialHeaders = []string{"authorization", "cookie", "proxy-authorization"}

// RedactWebhookCredentialHeaders removes credential-bearing fields in place.
func RedactWebhookCredentialHeaders(headers map[string][]string) {
	for name := range headers {
		for _, credential := range webhookCredentialHeaders {
			if strings.EqualFold(name, credential) {
				delete(headers, name)
				break
			}
		}
	}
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
