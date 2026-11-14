package mailgun

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
)

// UnwrapRecipientVariableContainer removes the private variable part before
// the original message is personalized or persisted. The bool reports whether
// a container was found; non-container messages are returned unchanged.
func UnwrapRecipientVariableContainer(raw []byte) ([]byte, []byte, bool, error) {
	outer, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, false, err
	}
	contentTypes := textproto.MIMEHeader(outer.Header).Values("Content-Type")
	found := false
	for _, contentType := range contentTypes {
		name, _, _ := strings.Cut(contentType, ";")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "multipart/mailgun-variables", "multipart/mailgun-recipient-variables":
			found = true
		}
	}
	if !found {
		return raw, nil, false, nil
	}
	invalid := func() ([]byte, []byte, bool, error) { return nil, nil, true, errPersonalizedMIME }
	if len(contentTypes) != 1 {
		return invalid()
	}
	kind, params, err := mime.ParseMediaType(contentTypes[0])
	if err != nil || kind != "multipart/mailgun-variables" || len(raw) > storage.MaxEmailBatchBytes || params["boundary"] == "" ||
		len(textproto.MIMEHeader(outer.Header).Values("X-Mailgun-Recipient-Variables")) != 0 ||
		!identityTransfer(textproto.MIMEHeader(outer.Header).Values("Content-Transfer-Encoding")) {
		return invalid()
	}
	body, err := io.ReadAll(outer.Body)
	if err != nil || !hasClosingBoundary(body, params["boundary"]) {
		return invalid()
	}
	if _, err := mimeparser.New().ReadEnvelope(bytes.NewReader(raw)); err != nil {
		return nil, nil, true, err
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	var variables, original []byte
	for count := 0; ; count++ {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || count >= 2 {
			return invalid()
		}
		types := part.Header.Values("Content-Type")
		if len(types) != 1 {
			return invalid()
		}
		partType, _, err := mime.ParseMediaType(types[0])
		if err != nil {
			return invalid()
		}
		switch partType {
		case "application/json":
			encoding := part.Header.Values("Content-Transfer-Encoding")
			if variables != nil || len(encoding) != 1 || !strings.EqualFold(strings.TrimSpace(encoding[0]), "base64") {
				return invalid()
			}
			encoded, err := io.ReadAll(part)
			if err != nil {
				return invalid()
			}
			compact := encoded[:0]
			for _, b := range encoded {
				if b != ' ' && b != '\t' {
					compact = append(compact, b)
				}
			}
			variables, err = io.ReadAll(io.LimitReader(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(compact)), maxRecipientVariablesBytes+1))
			if err != nil || len(variables) == 0 || len(variables) > maxRecipientVariablesBytes {
				return invalid()
			}
		case "message/rfc822":
			if original != nil || !identityTransfer(part.Header.Values("Content-Transfer-Encoding")) {
				return invalid()
			}
			original, err = io.ReadAll(io.LimitReader(part, storage.MaxEmailBatchBytes+1))
			if err != nil || len(original) == 0 || len(original) > storage.MaxEmailBatchBytes {
				return invalid()
			}
		default:
			return invalid()
		}
	}
	if variables == nil || original == nil {
		return invalid()
	}
	inner, err := mail.ReadMessage(bytes.NewReader(original))
	if err != nil {
		return invalid()
	}
	// The outer message can carry transport and application headers. Keep
	// trace and repeatable X-headers; for other fields the inner message wins.
	var prefix bytes.Buffer
	_, err = tools.RewriteMessageHeaders(raw, func(name string, field []byte) ([]byte, error) {
		lower := strings.ToLower(name)
		if lower == "mime-version" || strings.HasPrefix(lower, "content-") {
			return field, nil
		}
		if lower == "received" || strings.HasPrefix(lower, "x-") || len(textproto.MIMEHeader(inner.Header).Values(name)) == 0 {
			prefix.Write(field)
		}
		return field, nil
	})
	if err != nil {
		return invalid()
	}
	return append(prefix.Bytes(), original...), variables, true, nil
}

func hasClosingBoundary(body []byte, boundary string) bool {
	want := []byte("--" + boundary + "--")
	for len(body) != 0 {
		line, rest, found := bytes.Cut(body, []byte("\n"))
		if bytes.Equal(bytes.TrimRight(line, "\r \t"), want) {
			return true
		}
		if !found {
			break
		}
		body = rest
	}
	return false
}

func identityTransfer(values []string) bool {
	if len(values) == 0 {
		return true
	}
	if len(values) != 1 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(values[0])) {
	case "7bit", "8bit", "binary":
		return true
	default:
		return false
	}
}
