package qa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalidJSONRequest  = errors.New("invalid JSON assertion request")
	ErrInvalidJSONPointer  = errors.New("invalid JSON pointer")
	ErrInvalidJSONExpected = errors.New("invalid expected JSON")
	ErrInvalidJSONDocument = errors.New("invalid captured JSON")
)

// MaxJSONAssertionRequestBytes bounds the JSON assertion request envelope.
const MaxJSONAssertionRequestBytes = 16 << 10

const (
	maxJSONDocument = 1 << 20
	maxJSONExpected = 8 << 10
	maxJSONPointer  = 512
	maxJSONDepth    = 64
	maxJSONNodes    = 100000
)

// ParseJSONAssertionRequest accepts only the two string fields used by the check.
func ParseJSONAssertionRequest(ctx context.Context, data []byte) (string, []byte, error) {
	value, err := parseStrictJSON(ctx, data, MaxJSONAssertionRequestBytes)
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	object, ok := value.(map[string]any)
	if err != nil || !ok || len(object) != 2 {
		return "", nil, ErrInvalidJSONRequest
	}
	pointer, pointerOK := object["pointer"].(string)
	expected, expectedOK := object["expected_json"].(string)
	if !pointerOK || !expectedOK {
		return "", nil, ErrInvalidJSONRequest
	}
	return pointer, []byte(expected), nil
}

// CheckJSON compares an RFC 6901 pointer with a JSON value without exposing the actual value.
// Results are match, mismatch, or missing. Numbers are compared without floating-point rounding.
func CheckJSON(ctx context.Context, document []byte, pointer string, expected []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	tokens, err := parseJSONPointer(pointer)
	if err != nil {
		return "", ErrInvalidJSONPointer
	}
	want, err := parseStrictJSON(ctx, expected, maxJSONExpected)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrInvalidJSONExpected
	}
	value, err := parseStrictJSON(ctx, document, maxJSONDocument)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrInvalidJSONDocument
	}
	for _, token := range tokens {
		switch current := value.(type) {
		case map[string]any:
			var found bool
			value, found = current[token]
			if !found {
				return "missing", nil
			}
		case []any:
			if token == "" || (len(token) > 1 && token[0] == '0') {
				return "missing", nil
			}
			for _, c := range token {
				if c < '0' || c > '9' {
					return "missing", nil
				}
			}
			index, err := strconv.ParseUint(token, 10, 63)
			if err != nil || index >= uint64(len(current)) {
				return "missing", nil
			}
			value = current[index]
		default:
			return "missing", nil
		}
	}
	if reflect.DeepEqual(value, want) {
		return "match", nil
	}
	return "mismatch", nil
}

func parseJSONPointer(pointer string) ([]string, error) {
	if len(pointer) > maxJSONPointer || !utf8.ValidString(pointer) {
		return nil, ErrInvalidJSONPointer
	}
	if pointer == "" {
		return nil, nil
	}
	if pointer[0] != '/' {
		return nil, ErrInvalidJSONPointer
	}
	parts := strings.Split(pointer[1:], "/")
	for i, part := range parts {
		var decoded strings.Builder
		for j := 0; j < len(part); j++ {
			if part[j] != '~' {
				decoded.WriteByte(part[j])
				continue
			}
			j++
			if j >= len(part) || (part[j] != '0' && part[j] != '1') {
				return nil, ErrInvalidJSONPointer
			}
			if part[j] == '0' {
				decoded.WriteByte('~')
			} else {
				decoded.WriteByte('/')
			}
		}
		parts[i] = decoded.String()
	}
	return parts, nil
}

type jsonNumber string

type strictJSONReader struct {
	ctx     context.Context
	decoder *json.Decoder
	nodes   int
}

func parseStrictJSON(ctx context.Context, data []byte, limit int) (any, error) {
	if len(data) > limit || !utf8.Valid(data) || !ValidJSONSurrogates(data) {
		return nil, errors.New("invalid or oversized JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	reader := strictJSONReader{ctx: ctx, decoder: decoder}
	value, err := reader.value(0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("multiple or malformed JSON values")
	}
	return value, nil
}

// ValidateStrictJSON rejects malformed Unicode, duplicate keys and excessive nesting.
// It validates without changing the caller's representation of numbers or strings.
func ValidateStrictJSON(ctx context.Context, data []byte, limit int) error {
	_, err := parseStrictJSON(ctx, data, limit)
	return err
}

func (r *strictJSONReader) value(depth int) (any, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	r.nodes++
	if depth > maxJSONDepth || r.nodes > maxJSONNodes {
		return nil, errors.New("JSON complexity limit exceeded")
	}
	token, err := r.decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			object := map[string]any{}
			for r.decoder.More() {
				keyToken, err := r.decoder.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, errors.New("invalid JSON object key")
				}
				if _, exists := object[key]; exists {
					return nil, errors.New("duplicate JSON object key")
				}
				child, err := r.value(depth + 1)
				if err != nil {
					return nil, err
				}
				object[key] = child
			}
			if end, err := r.decoder.Token(); err != nil || end != json.Delim('}') {
				return nil, errors.New("invalid JSON object")
			}
			return object, nil
		case '[':
			array := []any{}
			for r.decoder.More() {
				child, err := r.value(depth + 1)
				if err != nil {
					return nil, err
				}
				array = append(array, child)
			}
			if end, err := r.decoder.Token(); err != nil || end != json.Delim(']') {
				return nil, errors.New("invalid JSON array")
			}
			return array, nil
		default:
			return nil, errors.New("unexpected JSON delimiter")
		}
	case json.Number:
		return normalizeJSONNumber(string(value))
	default:
		return value, nil
	}
}

// normalizeJSONNumber compares decimal values exactly without expanding exponents.
func normalizeJSONNumber(number string) (jsonNumber, error) {
	if len(number) > 128 {
		return "", errors.New("JSON number too long")
	}
	sign := ""
	if strings.HasPrefix(number, "-") {
		sign, number = "-", number[1:]
	}
	mantissa, exponentText, hasExponent := strings.Cut(strings.ToLower(number), "e")
	var exponent int64
	if hasExponent {
		parsed, err := strconv.ParseInt(exponentText, 10, 64)
		if err != nil || parsed < -1000000 || parsed > 1000000 {
			return "", errors.New("JSON exponent outside limit")
		}
		exponent = parsed
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0", nil
	}
	exponent -= int64(len(fraction))
	trimmed := strings.TrimRight(digits, "0")
	exponent += int64(len(digits) - len(trimmed))
	return jsonNumber(sign + trimmed + "e" + strconv.FormatInt(exponent, 10)), nil
}

// encoding/json replaces unmatched UTF-16 surrogates. Reject them to avoid false matches.
// ValidJSONSurrogates rejects unpaired Unicode escapes in JSON strings.
// Callers must also validate the JSON syntax and UTF-8 bytes.
func ValidJSONSurrogates(data []byte) bool {
	inString := false
	for i := 0; i < len(data); i++ {
		if !inString {
			if data[i] == '"' {
				inString = true
			}
			continue
		}
		if data[i] == '"' {
			inString = false
			continue
		}
		if data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return false
		}
		if data[i] != 'u' {
			continue
		}
		if i+4 >= len(data) {
			return false
		}
		code, err := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if code >= 0xdc00 && code <= 0xdfff {
			return false
		}
		if code >= 0xd800 && code <= 0xdbff {
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			low, err := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
			if err != nil || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}
