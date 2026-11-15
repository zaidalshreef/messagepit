package qa

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"golang.org/x/net/http/httpguts"
)

const MaxWebhookHMACRequestBytes = 4 << 10

// WebhookHMACAssertion describes a local check, including a transient test key.
type WebhookHMACAssertion struct {
	Header string
	Secret string
	Prefix string
}

func validWebhookHMACAssertion(check WebhookHMACAssertion) bool {
	return len(check.Header) <= maxHeaderNameBytes && httpguts.ValidHeaderFieldName(check.Header) &&
		len(check.Secret) > 0 && len(check.Secret) <= 1024 && len(check.Prefix) <= 128 && httpguts.ValidHeaderFieldValue(check.Prefix)
}

// ParseWebhookHMACRequest accepts only a header, transient test secret and optional prefix.
func ParseWebhookHMACRequest(ctx context.Context, data []byte) (WebhookHMACAssertion, error) {
	value, err := parseStrictJSON(ctx, data, MaxWebhookHMACRequestBytes)
	if ctx.Err() != nil {
		return WebhookHMACAssertion{}, ctx.Err()
	}
	object, ok := value.(map[string]any)
	if err != nil || !ok || len(object) < 2 || len(object) > 3 {
		return WebhookHMACAssertion{}, ErrInvalidHeaderRequest
	}
	header, headerOK := object["header"].(string)
	secret, secretOK := object["secret"].(string)
	check := WebhookHMACAssertion{Header: header, Secret: secret}
	if raw, present := object["prefix"]; present {
		prefix, prefixOK := raw.(string)
		if !prefixOK {
			return WebhookHMACAssertion{}, ErrInvalidHeaderRequest
		}
		check.Prefix = prefix
	} else if len(object) != 2 {
		return WebhookHMACAssertion{}, ErrInvalidHeaderRequest
	}
	if !headerOK || !secretOK || !validWebhookHMACAssertion(check) {
		return WebhookHMACAssertion{}, ErrInvalidHeaderRequest
	}
	return check, nil
}

// CheckWebhookHMAC checks one signature over the exact captured bytes.
// The secret, signature and body are not returned in the result.
func CheckWebhookHMAC(ctx context.Context, body, headerJSON []byte, check WebhookHMACAssertion) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !validWebhookHMACAssertion(check) {
		return "", ErrInvalidHeaderRequest
	}
	values, err := capturedHeaderValues(ctx, headerJSON, check.Header)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "missing", nil
	}
	if len(values) != 1 {
		return "", ErrInvalidHeaderDocument
	}
	if !strings.HasPrefix(values[0], check.Prefix) {
		return "mismatch", nil
	}
	encoded := strings.TrimPrefix(values[0], check.Prefix)
	if len(encoded) != sha256.Size*2 {
		return "mismatch", nil
	}
	digest, err := hex.DecodeString(encoded)
	if err != nil {
		return "mismatch", nil
	}
	mac := hmac.New(sha256.New, []byte(check.Secret))
	_, _ = mac.Write(body)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if hmac.Equal(digest, mac.Sum(nil)) {
		return "match", nil
	}
	return "mismatch", nil
}
