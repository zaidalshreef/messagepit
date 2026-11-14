package mailgun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/inbucket/html2text"
	"golang.org/x/net/html"
)

var errTemplateStorage = errors.New("unable to read template")

type templateSnapshot struct {
	environmentID, name string
	version             int64
	template            storage.EmailTemplate
	layout              *mailtemplate.Definition
	loaded              bool
}

// DevLab template versions are positive decimal revision numbers.
func parseTemplateVersion(value string) (int64, error) {
	version, err := strconv.ParseInt(value, 10, 64)
	if err != nil || version < 1 || version > 1<<52 || strconv.FormatInt(version, 10) != value {
		return 0, errors.New("invalid template version")
	}
	return version, nil
}

func renderMessageTemplate(ctx context.Context, environmentID string, msg *message) error {
	return renderMessageTemplateWith(ctx, environmentID, msg, nil, nil)
}

// A personalized MIME message can expand recipient markers in template source
// before model values are rendered and HTML-escaped.
func renderMessageTemplateWith(ctx context.Context, environmentID string, msg *message, snapshot *templateSnapshot, prepare func(string) (string, error)) error {
	invalid := errors.New("invalid or unavailable template")
	if environmentID == "" {
		return invalid
	}
	var template storage.EmailTemplate
	var layout *mailtemplate.Definition
	var err error
	if snapshot != nil && snapshot.loaded {
		if snapshot.environmentID != environmentID || snapshot.name != msg.template || snapshot.version != msg.templateVersion {
			return invalid
		}
		template = snapshot.template
		layout = snapshot.layout
	} else {
		template, err = storage.GetEmailTemplateByReferenceOrName(ctx, environmentID, msg.template)
		if err == nil && msg.templateVersion != 0 {
			template, err = storage.GetEmailTemplateRevision(ctx, environmentID, template.ID, msg.templateVersion)
		}
		if errors.Is(err, storage.ErrEmailTemplateNotFound) {
			return invalid
		}
		if err != nil {
			return errTemplateStorage
		}
		layout, err = storage.ResolveEmailTemplateLayout(ctx, environmentID, template)
		if errors.Is(err, storage.ErrInvalidEmailTemplate) || errors.Is(err, storage.ErrEmailTemplateChanged) {
			return invalid
		}
		if err != nil {
			return errTemplateStorage
		}
		if snapshot != nil {
			*snapshot = templateSnapshot{environmentID: environmentID, name: msg.template, version: msg.templateVersion, template: template, layout: layout, loaded: true}
		}
	}

	model := make(map[string]any, len(msg.variables))
	for key, value := range msg.variables {
		model[key] = value
	}
	if len(msg.templateData) != 0 {
		if qa.ValidateStrictJSON(ctx, msg.templateData, maxCustomHeaderBytes) != nil {
			return invalid
		}
		decoder := json.NewDecoder(bytes.NewReader(msg.templateData))
		decoder.UseNumber()
		var variables map[string]any
		if decoder.Decode(&variables) != nil || variables == nil {
			return invalid
		}
		for key, value := range variables {
			model[key] = value
		}
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return invalid
	}
	definition := template.Definition()
	if prepare != nil {
		definition.Text, err = prepare(definition.Text)
		if err == nil {
			definition.HTML, err = prepare(definition.HTML)
		}
		if err != nil {
			return err
		}
		if layout != nil {
			prepared := *layout
			prepared.Text, err = prepare(prepared.Text)
			if err == nil {
				prepared.HTML, err = prepare(prepared.HTML)
			}
			if err != nil {
				return err
			}
			layout = &prepared
		}
	}
	if msg.subject != "" {
		if len(msg.subject) > 4096 {
			return invalid
		}
		// A supplied subject is literal and overrides the saved subject.
		definition.Subject = "Template message"
	}
	rendered, err := mailtemplate.RenderWithLayout(definition, layout, raw)
	if err != nil {
		return invalid
	}
	if msg.subject == "" {
		msg.subject = rendered.Subject
	}
	if len(msg.subject) > 4096 || !validHeader(msg.subject) || strings.TrimSpace(msg.subject) == "" {
		return invalid
	}
	if msg.text == "" {
		msg.text = rendered.Text
	}
	if msg.html == "" {
		msg.html = rendered.HTML
	}
	if msg.generateText && msg.text == "" && msg.html != "" {
		msg.text, err = templatePlainText(msg.html)
		if err != nil {
			return invalid
		}
	}
	if len(msg.subject)+len(msg.text)+len(msg.ampHTML)+len(msg.html) > mailtemplate.MaxOutputBytes {
		return invalid
	}
	return nil
}

// Bound local HTML-to-text work and never retrieve linked resources.
func templatePlainText(source string) (string, error) {
	if len(source) > 256<<10 {
		return "", errors.New("HTML is too large")
	}
	tokenizer := html.NewTokenizer(strings.NewReader(source))
	elements := 0
	for {
		kind := tokenizer.Next()
		switch kind {
		case html.ErrorToken:
			if tokenizer.Err() != io.EOF {
				return "", tokenizer.Err()
			}
			text, err := html2text.FromString(source)
			if err != nil || len(text) > mailtemplate.MaxOutputBytes {
				return "", errors.New("unable to create text")
			}
			return text, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			elements++
			if elements > 1000 {
				return "", errors.New("too many HTML elements")
			}
		}
	}
}
