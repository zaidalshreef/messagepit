package mailadapter

import (
	"context"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
)

// MIMEHeaderMetadata combines application variables and message tags without
// changing the original MIME. Encoded words are decoded before tag validation.
func MIMEHeaderMetadata(ctx context.Context, headers mail.Header) (map[string]string, error) {
	values := textproto.MIMEHeader(headers)
	variables := values.Values("X-Mailgun-Variables")
	tags := values.Values("X-SES-MESSAGE-TAGS")
	if len(tags) == 0 {
		return VariableMetadata(ctx, variables)
	}
	var decodedTags []string
	encodedBytes, decodedBytes := 0, 0
	for i, group := range [][]string{variables, tags} {
		for _, header := range group {
			if ctx.Err() != nil || len(header) == 0 || len(header) > MaxJSONHeaderBytes-encodedBytes {
				return nil, errVariableMetadata
			}
			encodedBytes += len(header)
			decoded, err := DecodeMIMEHeader(header)
			if err != nil || len(decoded) > MaxJSONHeaderBytes-decodedBytes {
				return nil, errVariableMetadata
			}
			decodedBytes += len(decoded)
			if i == 1 {
				decodedTags = append(decodedTags, decoded)
			}
		}
	}
	metadata, err := VariableMetadata(ctx, variables)
	if err != nil {
		return nil, errVariableMetadata
	}
	for _, header := range decodedTags {
		for _, part := range strings.Split(header, ",") {
			name, value, found := strings.Cut(part, "=")
			name, value = strings.Trim(name, " \t"), strings.Trim(value, " \t")
			if !found || len(name) == 0 || len(name) > 256 || len(value) > 256 || !validMessageTagPart(name) || !validMessageTagPart(value) {
				return nil, errVariableMetadata
			}
			if _, exists := metadata[name]; exists {
				return nil, errVariableMetadata
			}
			metadata[name] = value
		}
	}
	if !storage.ValidCaptureMetadata(metadata) {
		return nil, errVariableMetadata
	}
	return metadata, nil
}

func validMessageTagPart(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
