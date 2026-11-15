package qa

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/net/http/httpguts"
)

var (
	ErrInvalidHeaderRequest  = errors.New("invalid header assertion request")
	ErrInvalidHeaderDocument = errors.New("invalid captured headers")
)

const (
	MaxHeaderAssertionRequestBytes = 8 << 10
	MaxCapturedHeaderJSONBytes     = 8 << 20
	maxHeaderNameBytes             = 256
	maxHeaderValueBytes            = 2048
)

// HeaderAssertion checks presence when Value is nil, or one exact value otherwise.
type HeaderAssertion struct {
	Name  string
	Value *string
}

func validHeaderAssertion(check HeaderAssertion) bool {
	return len(check.Name) <= maxHeaderNameBytes && httpguts.ValidHeaderFieldName(check.Name) &&
		(check.Value == nil || len(*check.Value) <= maxHeaderValueBytes && httpguts.ValidHeaderFieldValue(*check.Value))
}

// ParseHeaderAssertionRequest accepts a header name and optional exact value.
func ParseHeaderAssertionRequest(ctx context.Context, data []byte) (HeaderAssertion, error) {
	value, err := parseStrictJSON(ctx, data, MaxHeaderAssertionRequestBytes)
	if ctx.Err() != nil {
		return HeaderAssertion{}, ctx.Err()
	}
	object, ok := value.(map[string]any)
	if err != nil || !ok || len(object) < 1 || len(object) > 2 {
		return HeaderAssertion{}, ErrInvalidHeaderRequest
	}
	name, ok := object["name"].(string)
	if !ok {
		return HeaderAssertion{}, ErrInvalidHeaderRequest
	}
	check := HeaderAssertion{Name: name}
	if raw, present := object["value"]; present {
		value, ok := raw.(string)
		if !ok {
			return HeaderAssertion{}, ErrInvalidHeaderRequest
		}
		check.Value = &value
	} else if len(object) != 1 {
		return HeaderAssertion{}, ErrInvalidHeaderRequest
	}
	if !validHeaderAssertion(check) {
		return HeaderAssertion{}, ErrInvalidHeaderRequest
	}
	return check, nil
}

// CheckHeader compares names case-insensitively and each stored value exactly.
// It validates the complete document and returns no header content.
func CheckHeader(ctx context.Context, document []byte, check HeaderAssertion) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !validHeaderAssertion(check) {
		return "", ErrInvalidHeaderRequest
	}
	values, err := capturedHeaderValues(ctx, document, check.Name)
	if err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "missing", nil
	}
	for _, value := range values {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if check.Value == nil || value == *check.Value {
			return "match", nil
		}
	}
	return "mismatch", nil
}

// capturedHeaderValues validates the entire stored document before returning values.
func capturedHeaderValues(ctx context.Context, document []byte, requested string) ([]string, error) {
	if len(document) == 0 {
		return nil, nil
	}
	value, err := parseStrictJSON(ctx, document, MaxCapturedHeaderJSONBytes)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, ErrInvalidHeaderDocument
	}
	if value == nil {
		return nil, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, ErrInvalidHeaderDocument
	}
	var result []string
	for name, raw := range object {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, ErrInvalidHeaderDocument
		}
		if raw == nil {
			continue
		}
		values, ok := raw.([]any)
		if !ok {
			return nil, ErrInvalidHeaderDocument
		}
		for _, rawValue := range values {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			value, ok := rawValue.(string)
			if !ok || !httpguts.ValidHeaderFieldValue(value) {
				return nil, ErrInvalidHeaderDocument
			}
			if strings.EqualFold(name, requested) {
				result = append(result, value)
			}
		}
	}
	return result, nil
}
