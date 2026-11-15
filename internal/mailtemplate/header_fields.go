package mailtemplate

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"
)

const (
	maxHeaderFields           = 2000
	maxHeaderFieldSourceBytes = 10 << 20
	maxHeaderFieldOutputBytes = 32 << 20
)

// ErrOutputLimit indicates that rendered header fields exceed their allowance.
var ErrOutputLimit = errors.New("rendered header fields exceed output limit")

type headerField struct {
	literal  string
	template *compiledTemplate
}

// HeaderFields contains a reusable set of independently rendered header values.
type HeaderFields struct {
	fields     []headerField
	alias      string
	arrayAlias string
}

// CompileHeaderFields validates and compiles header values for reuse with many models.
func CompileHeaderFields(sources []string) (*HeaderFields, error) {
	if len(sources) > maxHeaderFields {
		return nil, ErrInvalid
	}
	var total, tags int
	var needsAliases bool
	for _, source := range sources {
		if len(source) > maxHeaderFieldSourceBytes-total || !utf8.ValidString(source) || !httpguts.ValidHeaderFieldValue(source) {
			return nil, ErrInvalid
		}
		total += len(source)
		if strings.Contains(source, "{{") {
			// Bound parser allocations before constructing template trees.
			count := strings.Count(source, "{{")
			if count > maxRenderWork-tags {
				return nil, ErrInvalid
			}
			tags += count
			if !safeSyntax(source) {
				return nil, ErrInvalid
			}
			needsAliases = needsAliases || usesCurrentProperty(source) || usesLoopIndex(source)
		}
	}
	alias, arrayAlias := "", ""
	if needsAliases {
		alias, arrayAlias = contextAliasesForSources(sources)
		if alias == "" || arrayAlias == "" {
			return nil, ErrInvalid
		}
	}
	plan := &HeaderFields{fields: make([]headerField, 0, len(sources)), alias: alias, arrayAlias: arrayAlias}
	work := 0
	for _, source := range sources {
		if !strings.Contains(source, "{{") {
			plan.fields = append(plan.fields, headerField{literal: source})
			continue
		}
		item, err := compileTemplateSource(source, alias, arrayAlias, true)
		if err != nil {
			return nil, err
		}
		tags := item.render.Tags()
		if item.validation != nil {
			tags = item.validation.Tags()
		}
		if !boundedWork(tags, 1, 1, &work, item.helpers, item.indexed) {
			return nil, ErrInvalid
		}
		plan.fields = append(plan.fields, headerField{template: &item})
	}
	return plan, nil
}

// Render validates one model and applies it to every field within maxBytes.
// Values use raw text rather than HTML escaping; header controls are rejected.
func (plan *HeaderFields) Render(raw json.RawMessage, maxBytes int) ([]string, error) {
	if plan == nil {
		return nil, ErrInvalid
	}
	if maxBytes < 0 {
		return nil, ErrOutputLimit
	}
	if maxBytes > maxHeaderFieldOutputBytes {
		maxBytes = maxHeaderFieldOutputBytes
	}
	model, largestArray, err := parseTemplateModel(raw)
	if err != nil {
		return nil, err
	}
	work := 0
	for _, field := range plan.fields {
		item := field.template
		if item == nil {
			continue
		}
		tags := item.render.Tags()
		if item.validation != nil {
			tags = item.validation.Tags()
		}
		if !boundedWork(tags, 1, largestArray, &work, item.helpers, item.indexed) ||
			(item.validation != nil && !validHelperInputs(item.validation.Tags(), []any{model}, item.helpers, item.alias, item.arrayAlias)) {
			return nil, ErrInvalid
		}
	}
	model = emptyNulls(model)
	if plan.alias != "" {
		model = wrapContext(model, plan.alias, plan.arrayAlias)
	}
	values := make([]string, 0, len(plan.fields))
	remaining := maxBytes
	for _, field := range plan.fields {
		value := field.literal
		if field.template != nil {
			out := limitedWriter{remaining: remaining}
			err := field.template.render.FRender(&out, model)
			if out.err != nil {
				return nil, ErrOutputLimit
			}
			if err != nil {
				return nil, ErrInvalid
			}
			value = out.String()
		} else if len(value) > remaining {
			return nil, ErrOutputLimit
		}
		if !httpguts.ValidHeaderFieldValue(value) {
			return nil, ErrInvalid
		}
		remaining -= len(value)
		values = append(values, value)
	}
	return values, nil
}
