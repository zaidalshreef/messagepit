package mailadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/transform"
)

// MaxJSONHeaderBytes bounds one unfolded JSON header.
const MaxJSONHeaderBytes = 32 << 10

var errVariableMetadata = errors.New("invalid application metadata headers")

// DecodeMIMEHeader decodes RFC 2047 words with the MIME charset registry.
func DecodeMIMEHeader(source string) (string, error) {
	decoder := mime.WordDecoder{CharsetReader: func(label string, input io.Reader) (io.Reader, error) {
		encoding, err := ianaindex.MIME.Encoding(label)
		if err != nil || encoding == nil {
			return nil, errVariableMetadata
		}
		return transform.NewReader(input, encoding.NewDecoder()), nil
	}}
	return decoder.DecodeHeader(source)
}

// VariableHeaderObject validates one unfolded application-variable JSON object.
func VariableHeaderObject(ctx context.Context, source string) (map[string]json.RawMessage, error) {
	if len(source) > MaxJSONHeaderBytes {
		return nil, errVariableMetadata
	}
	decoded, err := DecodeMIMEHeader(source)
	if err != nil {
		return nil, errVariableMetadata
	}
	return JSONHeaderObject(ctx, decoded)
}

// JSONHeaderObject validates raw JSON without interpreting MIME encoded words
// inside its string values.
func JSONHeaderObject(ctx context.Context, source string) (map[string]json.RawMessage, error) {
	if qa.ValidateStrictJSON(ctx, []byte(source), MaxJSONHeaderBytes) != nil {
		return nil, errVariableMetadata
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(source), &fields) != nil || fields == nil {
		return nil, errVariableMetadata
	}
	return fields, nil
}

// VariableMetadata combines non-conflicting headers into the shared string map.
func VariableMetadata(ctx context.Context, headers []string) (map[string]string, error) {
	fields := make(map[string]string)
	inputBytes := 0
	for _, header := range headers {
		inputBytes += len(header)
		if inputBytes > MaxJSONHeaderBytes {
			return nil, errVariableMetadata
		}
		object, err := VariableHeaderObject(ctx, header)
		if err != nil {
			return nil, err
		}
		for name, raw := range object {
			if _, exists := fields[name]; exists {
				return nil, errVariableMetadata
			}
			var value string
			raw = bytes.TrimSpace(raw)
			switch raw[0] {
			case '"':
				if json.Unmarshal(raw, &value) != nil {
					return nil, errVariableMetadata
				}
			case 'n':
			default:
				var compact bytes.Buffer
				if json.Compact(&compact, raw) != nil {
					return nil, errVariableMetadata
				}
				value = compact.String()
			}
			fields[name] = value
		}
	}
	if !storage.ValidCaptureMetadata(fields) {
		return nil, errVariableMetadata
	}
	return fields, nil
}
