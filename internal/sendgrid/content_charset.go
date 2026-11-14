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

const maxNonUTFTextParts = 4096

var errTextCharsetWorkLimit = errors.New("too many non-UTF-8 text parts")

// encodeTextContent preserves JSON Unicode in explicitly declared MIME charsets.
// All personalizations are prepared before standalone capture can begin.
func encodeTextContent(msg *mailSendRequest, prepared []preparedPersonalization) error {
	type encodedPart struct {
		index   int
		charset string
	}
	charsetCache := make(map[string]string)
	classify := func(contentType string) (string, error) {
		if charset, ok := charsetCache[contentType]; ok {
			return charset, nil
		}
		charset, err := nonUTFTextCharset(contentType)
		if err == nil {
			charsetCache[contentType] = charset
		}
		return charset, err
	}
	rootCharsets := make([]string, len(msg.Content))
	var rootPlan []encodedPart
	for i, part := range msg.Content {
		charset, err := classify(part.Type)
		if err != nil {
			return err
		}
		rootCharsets[i] = charset
		if charset != "" {
			rootPlan = append(rootPlan, encodedPart{index: i, charset: charset})
		}
	}
	// Count the actual prepared content before decoding any part. Unchanged
	// source slices can share a plan; template output is classified separately.
	plans := make([][]encodedPart, len(prepared))
	work := 0
	for i := range prepared {
		parts := prepared[i].content
		if len(parts) > 0 && len(parts) == len(msg.Content) && &parts[0] == &msg.Content[0] {
			plans[i] = rootPlan
		} else {
			for j, part := range parts {
				var charset string
				if j < len(msg.Content) && part.Type == msg.Content[j].Type {
					charset = rootCharsets[j]
				} else {
					var err error
					charset, err = classify(part.Type)
					if err != nil {
						return err
					}
				}
				if charset != "" {
					plans[i] = append(plans[i], encodedPart{index: j, charset: charset})
				}
			}
		}
		if len(plans[i]) > maxNonUTFTextParts-work {
			return errTextCharsetWorkLimit
		}
		work += len(plans[i])
	}
	remaining := storage.MaxEmailBatchBytes
	for i := range prepared {
		if len(plans[i]) == 0 {
			continue
		}
		parts := append([]content(nil), prepared[i].content...)
		for _, item := range plans[i] {
			part := parts[item.index]
			if !utf8.ValidString(part.Value) {
				return errors.New("invalid text content")
			}
			codec, err := ianaindex.MIME.Encoding(item.charset)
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
			parts[item.index].Value = encodedText
			parts[item.index].transferBase64 = true
		}
		prepared[i].content = parts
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
