package mailgun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
)

// ErrMIMETemplateInvalid indicates an unsupported or invalid template request.
var ErrMIMETemplateInvalid = errors.New("invalid or unavailable MIME template")

// RenderMIMETemplate resolves a scoped template before MIME capture. It keeps
// the original subject and attachments and removes template-only variables.
func RenderMIMETemplate(ctx context.Context, environmentID string, raw []byte) ([]byte, bool, error) {
	return renderMIMETemplate(ctx, environmentID, raw, storage.MaxEmailBatchBytes, nil, nil, nil, nil)
}

func renderMIMETemplate(ctx context.Context, environmentID string, raw []byte, limit int, snapshot *templateSnapshot, transformModel, prepare, finish func(string) (string, error)) ([]byte, bool, error) {
	original, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, false, ErrMIMETemplateInvalid
	}
	names := original.Header["X-Mailgun-Template-Name"]
	variables := original.Header["X-Mailgun-Template-Variables"]
	versions := original.Header["X-Mailgun-Template-Version"]
	if len(names) == 0 && len(variables) == 0 && len(versions) == 0 {
		return raw, false, nil
	}
	if len(names) != 1 || len(variables) > 1 || len(versions) > 1 {
		return nil, false, ErrMIMETemplateInvalid
	}
	name, err := mailadapter.DecodeMIMEHeader(names[0])
	if err != nil || strings.TrimSpace(name) == "" || !validHeader(name) {
		return nil, false, ErrMIMETemplateInvalid
	}
	model := make(map[string]json.RawMessage)
	for _, header := range original.Header["X-Mailgun-Variables"] {
		object, err := mailadapter.VariableHeaderObject(ctx, header)
		if err != nil {
			return nil, false, ErrMIMETemplateInvalid
		}
		for key, value := range object {
			if _, duplicate := model[key]; duplicate {
				return nil, false, ErrMIMETemplateInvalid
			}
			model[key] = value
		}
	}
	if len(variables) == 1 {
		object, err := mailadapter.VariableHeaderObject(ctx, variables[0])
		if err != nil {
			return nil, false, ErrMIMETemplateInvalid
		}
		for key, value := range object {
			model[key] = value
		}
	}
	var modelData any = model
	if transformModel != nil {
		modelData, _, err = transformHeaderObject(model, transformModel)
		if err != nil {
			if errors.Is(err, storage.ErrEmailBatchTooLarge) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, false, err
			}
			return nil, false, ErrMIMETemplateInvalid
		}
	}
	encoded, err := json.Marshal(modelData)
	if err != nil || len(encoded) > maxCustomHeaderBytes {
		return nil, false, ErrMIMETemplateInvalid
	}
	msg := &message{template: name, templateData: encoded, subject: "Template message"}
	if len(versions) == 1 {
		msg.templateVersion, err = parseTemplateVersion(versions[0])
		if err != nil {
			return nil, false, ErrMIMETemplateInvalid
		}
	}
	if err := renderMessageTemplateWith(ctx, environmentID, msg, snapshot, prepare); err != nil {
		if errors.Is(err, errTemplateStorage) {
			return nil, false, err
		}
		if errors.Is(err, storage.ErrEmailBatchTooLarge) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, false, err
		}
		return nil, false, ErrMIMETemplateInvalid
	}
	if finish != nil {
		msg.text, err = finish(msg.text)
		if err == nil {
			msg.html, err = finish(msg.html)
		}
		if err != nil {
			return nil, false, err
		}
		if len(msg.subject)+len(msg.text)+len(msg.html) > mailtemplate.MaxOutputBytes {
			return nil, false, storage.ErrEmailBatchTooLarge
		}
	}
	if msg.html == "" {
		return nil, false, ErrMIMETemplateInvalid
	}
	seenHTML := false
	output, err := mailadapter.TransformMIMEBody(ctx, raw, limit, func(mediaType, source string) (string, error) {
		if mediaType == "text/html" {
			seenHTML = true
			return msg.html, nil
		}
		if mediaType == "text/plain" && msg.text != "" {
			return msg.text, nil
		}
		return source, nil
	})
	if err != nil {
		if errors.Is(err, mailadapter.ErrPersonalizedMIME) {
			return nil, false, ErrMIMETemplateInvalid
		}
		return nil, false, err
	}
	if !seenHTML {
		return nil, false, ErrMIMETemplateInvalid
	}
	output, err = tools.RemoveMessageHeaders(output, []string{"X-Mailgun-Template-Name", "X-Mailgun-Template-Variables", "X-Mailgun-Template-Version"})
	if err != nil {
		return nil, false, ErrMIMETemplateInvalid
	}
	return output, true, nil
}
