package postmark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/cbroglie/mustache"
	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/serviceauth"
)

const maxClientTemplateValidationBytes = 160 << 10
const maxClientSuggestedFields = 1000

var errUnsupportedTemplateSuggestion = errors.New("unsupported template suggestion")

type clientTemplateValidationRequest struct {
	Subject, TextBody, HtmlBody, TemplateType, LayoutTemplate string
	TestRenderModel                                           json.RawMessage
	InlineCssForHtmlTestRender                                *bool
}

type clientTemplateValidationError struct {
	Message           string
	Line              *int
	CharacterPosition *int
}

type clientTemplateValidationSection struct {
	ContentIsValid   bool
	ValidationErrors []clientTemplateValidationError
	RenderedContent  string
}

type clientTemplateValidationResult struct {
	AllContentIsValid      bool
	Subject, TextBody      clientTemplateValidationSection
	HtmlBody               clientTemplateValidationSection
	SuggestedTemplateModel map[string]any
}

func validationDefinition(field int, source string) mailtemplate.Definition {
	definition := mailtemplate.Definition{Subject: "Local preview", Text: "Local preview"}
	switch field {
	case 0:
		definition.Subject = source
	case 1:
		definition.Text = source
	case 2:
		definition.Text, definition.HTML = "", source
	}
	return definition
}

func invalidValidationSection(section *clientTemplateValidationSection) {
	section.ContentIsValid = false
	section.ValidationErrors = append(section.ValidationErrors, clientTemplateValidationError{Message: "Invalid or unsupported template content"})
}

// suggestVariable adds a missing simple or dotted path without replacing test data.
func suggestVariable(model map[string]any, name string, created *int) error {
	parts := strings.Split(name, ".")
	for index, part := range parts {
		if part == "" {
			return errUnsupportedTemplateSuggestion
		}
		value, exists := model[part]
		if index == len(parts)-1 {
			if !exists {
				*created++
				if *created > maxClientSuggestedFields {
					return errUnsupportedTemplateSuggestion
				}
				model[part] = part + "_Value"
			} else {
				switch value.(type) {
				case map[string]any, []any:
					return errUnsupportedTemplateSuggestion
				}
			}
			return nil
		}
		if !exists {
			*created++
			if *created > maxClientSuggestedFields {
				return errUnsupportedTemplateSuggestion
			}
			child := make(map[string]any)
			model[part], value = child, child
		}
		child, ok := value.(map[string]any)
		if !ok {
			return errUnsupportedTemplateSuggestion
		}
		model = child
	}
	return nil
}

// ValidateClientTemplate validates a submitted draft without saving or sending it.
func ValidateClientTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if templateReadStopped(w, r) {
		return
	}
	token, err := readCredential(r)
	if templateReadStopped(w, r) {
		return
	}
	if err != nil {
		status := http.StatusUnauthorized
		if config.WorkspaceEnabled() {
			status, _ = serviceauth.CaptureError(err)
		}
		reject(w, status, 10, "Invalid service credential or environment")
		return
	}
	if values := r.Header.Values(tokenHeader); len(values) == 1 && strings.EqualFold(values[0], testToken) {
		reject(w, http.StatusUnprocessableEntity, 300, "The test token cannot be used with a template")
		return
	}
	select {
	case outboundReadSlots <- struct{}{}:
		defer func() { <-outboundReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Template validation is busy; retry")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		reject(w, http.StatusUnsupportedMediaType, 403, "Content-Type must be application/json")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxClientTemplateValidationBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(w, http.StatusRequestEntityTooLarge, 300, "Request body too large")
		} else if !templateReadStopped(w, r) {
			reject(w, http.StatusBadRequest, 402, "Unable to read request")
		}
		return
	}
	if qa.ValidateStrictJSON(ctx, data, maxClientTemplateValidationBytes) != nil || !uniqueJSONFields(data) {
		if !templateReadStopped(w, r) {
			reject(w, http.StatusUnprocessableEntity, 402, "Invalid JSON")
		}
		return
	}
	var input *clientTemplateValidationRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input == nil {
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported template fields")
		return
	}
	if input.Subject == "" && input.TextBody == "" && input.HtmlBody == "" {
		reject(w, http.StatusUnprocessableEntity, 1109, "No template content supplied")
		return
	}
	if input.TemplateType != "" && input.TemplateType != "Standard" || input.LayoutTemplate != "" {
		reject(w, http.StatusUnprocessableEntity, 1122, "Layout template validation is unavailable")
		return
	}
	modelRaw := input.TestRenderModel
	if len(modelRaw) == 0 || bytes.Equal(bytes.TrimSpace(modelRaw), []byte("null")) {
		modelRaw = json.RawMessage(`{}`)
	}
	if _, err := mailtemplate.Render(validationDefinition(0, "Local preview"), modelRaw); err != nil {
		reject(w, http.StatusUnprocessableEntity, 1122, "Invalid template test data")
		return
	}
	var model map[string]any
	modelDecoder := json.NewDecoder(bytes.NewReader(modelRaw))
	modelDecoder.UseNumber()
	if modelDecoder.Decode(&model) != nil || model == nil {
		reject(w, http.StatusUnprocessableEntity, 1122, "Invalid template test data")
		return
	}
	result := clientTemplateValidationResult{AllContentIsValid: true, SuggestedTemplateModel: model}
	sections := []*clientTemplateValidationSection{&result.Subject, &result.TextBody, &result.HtmlBody}
	sources := []string{input.Subject, input.TextBody, input.HtmlBody}
	created := 0
	for index, source := range sources {
		section := sections[index]
		section.ContentIsValid, section.ValidationErrors = true, []clientTemplateValidationError{}
		if source == "" {
			continue
		}
		if err := mailtemplate.Validate(validationDefinition(index, source)); err != nil {
			invalidValidationSection(section)
			result.AllContentIsValid = false
			continue
		}
		parsed, err := mustache.ParseStringPartialsRaw(source, &mustache.StaticProvider{}, index != 2)
		if err != nil {
			reject(w, http.StatusUnprocessableEntity, 1122, "Template suggestions support simple variables only")
			return
		}
		for _, tag := range parsed.Tags() {
			if tag.Type() != mustache.Variable || tag.Name() == "." || suggestVariable(model, tag.Name(), &created) != nil {
				reject(w, http.StatusUnprocessableEntity, 1122, "Template suggestions support simple variables only")
				return
			}
		}
	}
	modelRaw, err = json.Marshal(model)
	if err != nil {
		reject(w, http.StatusUnprocessableEntity, 1122, "Invalid template test data")
		return
	}
	if _, err := mailtemplate.Render(validationDefinition(0, "Local preview"), modelRaw); err != nil {
		reject(w, http.StatusUnprocessableEntity, 1122, "Suggested template data exceeds local limits")
		return
	}
	total := 0
	for index, source := range sources {
		section := sections[index]
		if source == "" || !section.ContentIsValid {
			continue
		}
		rendered, err := mailtemplate.Render(validationDefinition(index, source), modelRaw)
		if err == nil && index == 2 && (input.InlineCssForHtmlTestRender == nil || *input.InlineCssForHtmlTestRender) {
			rendered.HTML, err = mailtemplate.InlineCSS(rendered.HTML)
		}
		if err != nil {
			invalidValidationSection(section)
			result.AllContentIsValid = false
			continue
		}
		switch index {
		case 0:
			section.RenderedContent = rendered.Subject
		case 1:
			section.RenderedContent = rendered.Text
		case 2:
			section.RenderedContent = rendered.HTML
		}
		total += len(section.RenderedContent)
		if total > mailtemplate.MaxOutputBytes {
			reject(w, http.StatusUnprocessableEntity, 1122, "Rendered content exceeds local limits")
			return
		}
	}
	if templateReadStopped(w, r) {
		return
	}
	current, err := readCredential(r)
	if templateReadStopped(w, r) {
		return
	}
	if err != nil || current.ID != token.ID || current.EnvironmentID != token.EnvironmentID {
		reject(w, http.StatusUnauthorized, 10, "Invalid service credential or environment")
		return
	}
	respond(w, http.StatusOK, result)
}
