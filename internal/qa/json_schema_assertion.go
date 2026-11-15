package qa

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

var ErrInvalidJSONSchema = errors.New("invalid or unsupported JSON schema")

const (
	MaxJSONSchemaAssertionRequestBytes = 16 << 10
	maxJSONSchemaBytes                 = 8 << 10
	MaxJSONSchemaDocumentBytes         = 64 << 10
	maxSchemaJSONNodes                 = 4096
	maxSchemaNodes                     = 128
	maxSchemaRequired                  = 64
	maxSchemaJSONDepth                 = 32
	schemaDraft                        = "https://json-schema.org/draft/2020-12/schema"
)

// ParseJSONSchemaAssertionRequest accepts one JSON-encoded schema string.
func ParseJSONSchemaAssertionRequest(ctx context.Context, data []byte) ([]byte, error) {
	value, err := parseStrictJSON(ctx, data, MaxJSONSchemaAssertionRequestBytes)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	object, ok := value.(map[string]any)
	if err != nil || !ok || len(object) != 1 {
		return nil, ErrInvalidJSONRequest
	}
	schema, ok := object["schema_json"].(string)
	if !ok {
		return nil, ErrInvalidJSONRequest
	}
	return []byte(schema), nil
}

type denySchemaLoader struct{}

func (denySchemaLoader) Load(string) (any, error) {
	return nil, errors.New("external schema loading is disabled")
}

// CheckJSONSchema validates a bounded, local-only subset of JSON Schema 2020-12.
// Unsupported keywords fail before validation; the result never contains captured content.
func CheckJSONSchema(ctx context.Context, document, schema []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	schemaValue, err := parseStrictJSON(ctx, schema, maxJSONSchemaBytes)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrInvalidJSONSchema
	}
	schemaValue, err = boundedSchemaJSON(ctx, schemaValue)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrInvalidJSONSchema
	}
	count := 0
	if err := validateSchemaKeywords(schemaValue, true, &count); err != nil {
		return "", ErrInvalidJSONSchema
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(denySchemaLoader{})
	if err := compiler.AddResource("https://devlab.invalid/schema", schemaValue); err != nil {
		return "", ErrInvalidJSONSchema
	}
	compiled, err := compiler.Compile("https://devlab.invalid/schema")
	if err != nil {
		return "", ErrInvalidJSONSchema
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	value, err := parseStrictJSON(ctx, document, MaxJSONSchemaDocumentBytes)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrInvalidJSONDocument
	}
	value, err = boundedSchemaJSON(ctx, value)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", ErrInvalidJSONDocument
	}
	err = compiled.Validate(value)
	if err2 := ctx.Err(); err2 != nil {
		return "", err2
	}
	if err != nil {
		var validation *jsonschema.ValidationError
		if errors.As(err, &validation) {
			return "mismatch", nil
		}
		return "", err
	}
	return "match", nil
}

// The library uses exact rational arithmetic. Bound exponent and digits before
// passing untrusted numbers to it, and prevent deep or enormous traversals.
func boundedSchemaJSON(ctx context.Context, value any) (any, error) {
	nodes := 0
	var visit func(any, int) (any, error)
	visit = func(v any, depth int) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		nodes++
		if nodes > maxSchemaJSONNodes || depth > maxSchemaJSONDepth {
			return nil, errors.New("JSON complexity limit")
		}
		switch x := v.(type) {
		case jsonNumber:
			number := string(x)
			coefficient, exponent, hasExponent := strings.Cut(number, "e")
			if len(strings.TrimPrefix(coefficient, "-")) > 64 {
				return nil, errors.New("number precision limit")
			}
			if hasExponent {
				n, err := strconv.ParseInt(exponent, 10, 64)
				if err != nil || n < -128 || n > 128 {
					return nil, errors.New("number exponent limit")
				}
			}
			return json.Number(number), nil
		case map[string]any:
			for k, child := range x {
				converted, err := visit(child, depth+1)
				if err != nil {
					return nil, err
				}
				x[k] = converted
			}
		case []any:
			for i, child := range x {
				converted, err := visit(child, depth+1)
				if err != nil {
					return nil, err
				}
				x[i] = converted
			}
		}
		return v, nil
	}
	return visit(value, 0)
}

func validateSchemaKeywords(value any, root bool, count *int) error {
	*count++
	if *count > maxSchemaNodes {
		return errors.New("schema complexity limit")
	}
	if _, ok := value.(bool); ok {
		return nil
	}
	schema, ok := value.(map[string]any)
	if !ok {
		return errors.New("invalid schema")
	}
	for key, item := range schema {
		switch key {
		case "$schema":
			if !root || item != schemaDraft {
				return errors.New("unsupported dialect")
			}
			delete(schema, key) // The compiler uses the pinned dialect and never fetches it.
		case "properties":
			properties, ok := item.(map[string]any)
			if !ok {
				return errors.New("invalid properties")
			}
			for _, child := range properties {
				if err := validateSchemaKeywords(child, false, count); err != nil {
					return err
				}
			}
		case "items", "additionalProperties":
			if err := validateSchemaKeywords(item, false, count); err != nil {
				return err
			}
		case "required":
			names, ok := item.([]any)
			if !ok || len(names) > maxSchemaRequired {
				return errors.New("unsupported required list")
			}
		case "minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties":
			if !schemaBoundedCount(item) {
				return errors.New("unsupported schema count")
			}
		case "const":
			if !schemaScalar(item) {
				return errors.New("unsupported const")
			}
		case "enum":
			options, ok := item.([]any)
			if !ok || len(options) > 32 {
				return errors.New("unsupported enum")
			}
			for _, option := range options {
				if !schemaScalar(option) {
					return errors.New("unsupported enum value")
				}
			}
		case "type", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf", "title", "description":
			// The library validates keyword values against the draft's metaschema.
		default:
			return errors.New("unsupported schema keyword")
		}
	}
	return nil
}

func schemaScalar(v any) bool {
	switch v.(type) {
	case nil, bool, string, json.Number:
		return true
	default:
		return false
	}
}

// JSON Schema counts can exceed machine integers. Reject values beyond the
// body limit before the validator converts them to a native int.
func schemaBoundedCount(value any) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	count, ok := new(big.Rat).SetString(string(number))
	return ok && count.IsInt() && count.Sign() >= 0 && count.Cmp(big.NewRat(MaxJSONSchemaDocumentBytes, 1)) <= 0
}
