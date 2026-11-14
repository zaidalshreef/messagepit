package mailgun

import (
	"bytes"
	"context"
	"encoding/json"
	"net/mail"
	"sort"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

// Personalize JSON values before serializing them, never the JSON source.
func personalizeMIMEVariableHeader(ctx context.Context, name, source, decoded string, original []byte, recipient *mail.Address, values map[string]string, remaining *int) ([]byte, error) {
	object, err := mailadapter.VariableHeaderObject(ctx, source)
	if err != nil {
		if strings.Contains(decoded, "%recipient") {
			return nil, errPersonalizedMIME
		}
		return original, nil
	}
	result, changed, err := personalizeHeaderObject(object, recipient, values, remaining)
	if err != nil {
		return nil, err
	}
	if !changed {
		return original, nil
	}
	keys := make([]string, 0, len(result))
	for key := range result {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ending := "\n"
	if bytes.HasSuffix(original, []byte("\r\n")) {
		ending = "\r\n"
	}
	var output bytes.Buffer
	for _, key := range keys {
		encodedKey, _ := json.Marshal(key)
		encodedValue, err := json.Marshal(result[key])
		if err != nil || len(encodedKey)+1+len(encodedValue) > maxVariablePairBytes {
			return nil, errPersonalizedMIME
		}
		output.WriteString(name + ": {")
		output.Write(encodedKey)
		output.WriteByte(':')
		output.Write(encodedValue)
		output.WriteString("}" + ending)
	}
	return output.Bytes(), nil
}

// The event header is a single JSON object, so unlike variable headers it
// must never be split into multiple fields.
func personalizeSMTPAPIHeader(ctx context.Context, name, source string, original []byte, recipient *mail.Address, values map[string]string, remaining *int) ([]byte, error) {
	object, err := mailadapter.JSONHeaderObject(ctx, source)
	return personalizeSingleJSONHeader(name, source, original, object, err, recipient, values, remaining)
}

func personalizeTemplateVariablesHeader(ctx context.Context, name, source string, original []byte, recipient *mail.Address, values map[string]string, remaining *int) ([]byte, error) {
	object, err := mailadapter.VariableHeaderObject(ctx, source)
	return personalizeSingleJSONHeader(name, source, original, object, err, recipient, values, remaining)
}

func personalizeSingleJSONHeader(name, source string, original []byte, object map[string]json.RawMessage, err error, recipient *mail.Address, values map[string]string, remaining *int) ([]byte, error) {
	if err != nil {
		if strings.Contains(source, "%recipient") {
			return nil, errPersonalizedMIME
		}
		return original, nil
	}
	result, changed, err := personalizeHeaderObject(object, recipient, values, remaining)
	if err != nil {
		return nil, err
	}
	if !changed {
		return original, nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, errPersonalizedMIME
	}
	if len(encoded) > mailadapter.MaxJSONHeaderBytes {
		return nil, storage.ErrEmailBatchTooLarge
	}
	ending := "\n"
	if bytes.HasSuffix(original, []byte("\r\n")) {
		ending = "\r\n"
	}
	return []byte(name + ": " + string(encoded) + ending), nil
}

func personalizeHeaderObject(object map[string]json.RawMessage, recipient *mail.Address, values map[string]string, remaining *int) (map[string]any, bool, error) {
	return transformHeaderObject(object, func(item string) (string, error) {
		if !strings.Contains(item, "%recipient") {
			return item, nil
		}
		rendered, err := expandRecipientText(item, recipient, values, remaining)
		if err != nil {
			return "", err
		}
		if !validHeader(rendered) {
			return "", errPersonalizedMIME
		}
		return rendered, nil
	})
}

func transformHeaderObject(object map[string]json.RawMessage, transform func(string) (string, error)) (map[string]any, bool, error) {
	result := make(map[string]any, len(object))
	changed := false
	for key, raw := range object {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) != nil {
			return nil, false, errPersonalizedMIME
		}
		value, modified, err := transformJSONValue(value, transform)
		if err != nil {
			return nil, false, err
		}
		result[key], changed = value, changed || modified
	}
	return result, changed, nil
}

func transformJSONValue(value any, transform func(string) (string, error)) (any, bool, error) {
	switch item := value.(type) {
	case string:
		rendered, err := transform(item)
		if err != nil {
			return nil, false, err
		}
		return rendered, rendered != item, nil
	case []any:
		changed := false
		for i := range item {
			var modified bool
			var err error
			item[i], modified, err = transformJSONValue(item[i], transform)
			if err != nil {
				return nil, false, err
			}
			changed = changed || modified
		}
		return item, changed, nil
	case map[string]any:
		changed := false
		for key, child := range item {
			rendered, modified, err := transformJSONValue(child, transform)
			if err != nil {
				return nil, false, err
			}
			item[key], changed = rendered, changed || modified
		}
		return item, changed, nil
	default:
		return value, false, nil
	}
}
