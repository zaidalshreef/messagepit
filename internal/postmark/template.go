package postmark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/storage"
)

type templateEmail struct {
	email
	TemplateId    json.RawMessage
	TemplateAlias json.RawMessage
	TemplateModel json.RawMessage
	InlineCss     json.RawMessage
}

type templateValidationError struct {
	code    int
	message string
}

func (e *templateValidationError) Error() string { return e.message }

func invalidTemplate(code int, message string) (storage.EmailCapture, result, error) {
	return storage.EmailCapture{}, result{}, &templateValidationError{code: code, message: message}
}

// Validate only the batch envelope here; each message is validated separately.
func templateBatchPayloads(data []byte) ([]json.RawMessage, error) {
	invalid := errors.New("invalid template batch")
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, invalid
	}
	var messages json.RawMessage
	seen := false
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || !strings.EqualFold(name, "Messages") || seen {
			return nil, invalid
		}
		seen = true
		if decoder.Decode(&messages) != nil {
			return nil, invalid
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || !seen {
		return nil, invalid
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, invalid
	}
	var payloads []json.RawMessage
	if json.Unmarshal(messages, &payloads) != nil {
		return nil, invalid
	}
	return payloads, nil
}

func prepareTemplate(ctx context.Context, payload []byte, environmentID, correlation string) (storage.EmailCapture, result, error) {
	invalid := func() (storage.EmailCapture, result, error) {
		return invalidTemplate(300, "Invalid or unsupported email fields")
	}
	var message *templateEmail
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if !uniqueJSONFields(payload) || decoder.Decode(&message) != nil || message == nil {
		return invalid()
	}
	// Template sends cannot carry an overriding subject or body, even if empty.
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil {
		return invalid()
	}
	for name := range fields {
		if strings.EqualFold(name, "Subject") || strings.EqualFold(name, "TextBody") || strings.EqualFold(name, "HtmlBody") {
			return invalidTemplate(1123, "Template messages cannot include subject or body")
		}
	}
	var reference string
	if len(message.TemplateId) != 0 && !bytes.Equal(bytes.TrimSpace(message.TemplateId), []byte("null")) {
		rawID := strings.TrimSpace(string(message.TemplateId))
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != rawID {
			return invalidTemplate(1101, "Template not found")
		}
		reference = rawID
	} else if len(message.TemplateAlias) != 0 {
		if json.Unmarshal(message.TemplateAlias, &reference) != nil || reference == "" || !storage.ValidEmailTemplateReference(reference) || reference[0] >= '0' && reference[0] <= '9' {
			return invalidTemplate(1101, "Template not found")
		}
	} else {
		return invalidTemplate(1101, "Template not found")
	}
	if len(message.TemplateModel) == 0 || bytes.Equal(bytes.TrimSpace(message.TemplateModel), []byte("null")) {
		return invalidTemplate(1120, "Template model is required")
	}
	inline := true
	if len(message.InlineCss) != 0 {
		if bytes.Equal(bytes.TrimSpace(message.InlineCss), []byte("null")) || json.Unmarshal(message.InlineCss, &inline) != nil {
			return invalid()
		}
	}
	template, _, err := storage.GetEmailClientTemplate(ctx, environmentID, reference)
	if errors.Is(err, storage.ErrEmailTemplateNotFound) {
		return invalidTemplate(1101, "Template not found")
	}
	if err != nil {
		return storage.EmailCapture{}, result{}, err
	}
	layout, err := storage.ResolveEmailTemplateLayout(ctx, environmentID, template)
	if errors.Is(err, storage.ErrInvalidEmailTemplate) || errors.Is(err, storage.ErrEmailTemplateChanged) {
		return invalidTemplate(1101, "Template not found")
	}
	if err != nil {
		return storage.EmailCapture{}, result{}, err
	}
	rendered, err := mailtemplate.RenderWithLayout(template.Definition(), layout, message.TemplateModel)
	if err != nil {
		return invalidTemplate(1122, "Invalid template model or rendered content")
	}
	if inline && rendered.HTML != "" {
		rendered.HTML, err = mailtemplate.InlineCSS(rendered.HTML)
		if err != nil || len(rendered.Subject)+len(rendered.Text)+len(rendered.HTML) > mailtemplate.MaxOutputBytes {
			return invalidTemplate(1122, "Unable to inline template styles within local limits")
		}
	}
	message.Subject, message.TextBody, message.HtmlBody = rendered.Subject, rendered.Text, rendered.HTML
	capture, response, err := prepareEmail(&message.email, correlation)
	if err != nil {
		if errors.Is(err, errUnavailableStream) {
			return storage.EmailCapture{}, result{}, err
		}
		return invalid()
	}
	return capture, response, nil
}
