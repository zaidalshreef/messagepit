package sendgrid

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/text/encoding/ianaindex"
)

// encodeTextContent preserves JSON Unicode in explicitly declared MIME charsets.
// All personalizations are prepared before standalone capture can begin.
func encodeTextContent(msg *mailSendRequest, prepared []preparedPersonalization) error {
	needsEncoding := false
	for _, part := range msg.Content {
		charset, err := nonUTFTextCharset(part.Type)
		if err != nil {
			return err
		}
		if charset != "" {
			needsEncoding = true
			break
		}
	}
	if !needsEncoding {
		return nil
	}
	remaining := storage.MaxEmailBatchBytes
	for i := range prepared {
		var parts []content
		for j, part := range prepared[i].content {
			charset, err := nonUTFTextCharset(part.Type)
			if err != nil {
				return err
			}
			if charset == "" {
				continue
			}
			if !utf8.ValidString(part.Value) {
				return errors.New("invalid text content")
			}
			codec, err := ianaindex.MIME.Encoding(charset)
			if err != nil || codec == nil {
				return errors.New("unsupported text content charset")
			}
			encoded, err := codec.NewEncoder().String(part.Value)
			if err != nil {
				return errors.New("text content cannot be represented in its charset")
			}
			encodedLen := base64.StdEncoding.EncodedLen(len(encoded))
			if encodedLen > 0 {
				encodedLen += 2 * ((encodedLen - 1) / 76)
			}
			recipients := len(msg.Personalizations[i].To)
			if encodedLen > remaining/recipients {
				return errExpandedPersonalization
			}
			remaining -= encodedLen * recipients
			encodedText := base64.StdEncoding.EncodeToString([]byte(encoded))
			var wrapped strings.Builder
			wrapped.Grow(encodedLen)
			for len(encodedText) > 76 {
				wrapped.WriteString(encodedText[:76])
				wrapped.WriteString("\r\n")
				encodedText = encodedText[76:]
			}
			wrapped.WriteString(encodedText)
			encodedText = wrapped.String()
			// The inbox parser and IANA registry do not share every charset
			// alias. Verify the actual local decoder before accepting bytes.
			candidate := fmt.Sprintf("MIME-Version: 1.0\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", part.Type, encodedText)
			decoded, err := mimeparser.New().ReadParts(strings.NewReader(candidate))
			if err != nil || decoded == nil || len(decoded.Errors) != 0 || !bytes.Equal(decoded.Content, []byte(part.Value)) {
				return errors.New("text content charset cannot be inspected losslessly")
			}
			if parts == nil {
				parts = append([]content(nil), prepared[i].content...)
			}
			parts[j].Value = encodedText
			parts[j].transferBase64 = true
		}
		if parts != nil {
			prepared[i].content = parts
		}
	}
	return nil
}

func nonUTFTextCharset(contentType string) (string, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", errors.New("invalid content type")
	}
	charset := strings.TrimSpace(params["charset"])
	if !strings.HasPrefix(mediaType, "text/") || charset == "" || strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "utf8") {
		return "", nil
	}
	return charset, nil
}
