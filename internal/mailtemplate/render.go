// Package mailtemplate renders bounded, local email templates.
package mailtemplate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cbroglie/mustache"
	"github.com/coreydaley/messagepit/internal/qa"
	"golang.org/x/net/http/httpguts"
)

const (
	maxBodyBytes    = 64 << 10
	maxModelBytes   = 32 << 10
	maxModelNodes   = 1000
	maxModelDepth   = 16
	maxArrayItems   = 100
	maxStringBytes  = 4096
	maxSectionDepth = 4
	maxRenderWork   = 10000
	// MaxOutputBytes bounds the combined rendered subject and bodies.
	MaxOutputBytes = 1 << 20
)

var ErrInvalid = errors.New("invalid or unsupported template or test data")

// Definition is the shared subject and message content of a template.
type Definition struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
	HTML    string `json:"html"`
}

// Validate checks the saved content without executing a template.
func Validate(definition Definition) error {
	_, err := compile(definition)
	return err
}

type compiledTemplate struct {
	render     *mustache.Template
	validation *mustache.Template
	helpers    map[string]templateHelper
	alias      string
	arrayAlias string
	indexed    bool
}

func compile(definition Definition) ([]compiledTemplate, error) {
	if definition.Subject == "" || len(definition.Subject) > 4096 || !httpguts.ValidHeaderFieldValue(definition.Subject) ||
		(definition.Text == "" && definition.HTML == "") || len(definition.Text) > maxBodyBytes || len(definition.HTML) > maxBodyBytes {
		return nil, ErrInvalid
	}
	alias, arrayAlias := "", ""
	if usesCurrentProperty(definition.Subject) || usesCurrentProperty(definition.Text) || usesCurrentProperty(definition.HTML) ||
		usesLoopIndex(definition.Subject) || usesLoopIndex(definition.Text) || usesLoopIndex(definition.HTML) {
		alias, arrayAlias = contextAliases(definition)
		if alias == "" || arrayAlias == "" {
			return nil, ErrInvalid
		}
	}
	compiled := make([]compiledTemplate, 0, 3)
	for index, source := range []string{definition.Subject, definition.Text, definition.HTML} {
		item, err := compileTemplateSource(source, alias, arrayAlias, index != 2)
		if err != nil {
			return nil, err
		}
		compiled = append(compiled, item)
	}
	return compiled, nil
}

func compileTemplateSource(source, alias, arrayAlias string, raw bool) (compiledTemplate, error) {
	if !utf8.ValidString(source) || !safeSyntax(source) {
		return compiledTemplate{}, ErrInvalid
	}
	indexed := usesLoopIndex(source)
	renderSource, validationSource, helpers, err := expandTemplateHelpers(source, alias, arrayAlias, indexed)
	if err != nil {
		return compiledTemplate{}, ErrInvalid
	}
	// Never use the library's default file-backed partial provider.
	template, err := mustache.ParseStringPartialsRaw(renderSource, &mustache.StaticProvider{}, raw)
	if err != nil || !validTags(template.Tags(), 0, indexed) {
		return compiledTemplate{}, ErrInvalid
	}
	item := compiledTemplate{render: template, helpers: helpers, alias: alias, arrayAlias: arrayAlias, indexed: indexed}
	if len(helpers) != 0 {
		item.validation, err = mustache.ParseStringPartialsRaw(validationSource, &mustache.StaticProvider{}, raw)
		if err != nil {
			return compiledTemplate{}, ErrInvalid
		}
	}
	return item, nil
}

// Disallow custom delimiters and partials, and bound parser recursion before parsing.
func safeSyntax(source string) bool {
	depth := 0
	for len(source) > 0 {
		start := strings.Index(source, "{{")
		if start < 0 {
			break
		}
		source = source[start+2:]
		end := strings.Index(source, "}}")
		if end < 0 {
			return false
		}
		tag := strings.TrimSpace(source[:end])
		if tag == "" {
			return false
		}
		switch tag[0] {
		case '>', '=':
			return false
		case '#', '^':
			depth++
			if depth > maxSectionDepth {
				return false
			}
		case '/':
			depth--
			if depth < 0 {
				return false
			}
		}
		source = source[end+2:]
	}
	return depth == 0
}

func validTagName(name string) bool {
	if name == "." {
		return true
	}
	if name == "" || len(name) > 256 || strings.Count(name, ".") > maxModelDepth || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || strings.Contains(name, "..") {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.')
	})
}

func validTags(tags []mustache.Tag, depth int, indexed bool) bool {
	for _, tag := range tags {
		name := tag.Name()
		internal := indexed && (name == indexFrameValue || name == indexFrameIndex)
		if indexed && (tag.Type() == mustache.Section || tag.Type() == mustache.InvertedSection) && strings.HasSuffix(name, "."+indexedArrayMethod) {
			name = strings.TrimSuffix(name, "."+indexedArrayMethod)
		}
		if !internal && !validTagName(name) {
			return false
		}
		switch tag.Type() {
		case mustache.Variable:
		case mustache.Section, mustache.InvertedSection:
			nextDepth := depth + 1
			if indexed && tag.Name() == indexFrameValue {
				nextDepth = depth
			}
			if nextDepth > maxSectionDepth || !validTags(tag.Tags(), nextDepth, indexed) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Render validates a JSON object and renders each field without external access.
func Render(definition Definition, raw json.RawMessage) (Definition, error) {
	compiled, err := compile(definition)
	if err != nil {
		return Definition{}, err
	}
	model, largestArray, err := parseTemplateModel(raw)
	if err != nil {
		return Definition{}, err
	}
	work := 0
	for _, template := range compiled {
		tags := template.render.Tags()
		if template.validation != nil {
			// The validation tree retains the explicit helper kinds. The render
			// tree loses that distinction when helpers become Mustache sections.
			tags = template.validation.Tags()
		}
		if !boundedWork(tags, 1, largestArray, &work, template.helpers, template.indexed) {
			return Definition{}, ErrInvalid
		}
		if template.validation != nil && !validHelperInputs(template.validation.Tags(), []any{model}, template.helpers, template.alias, template.arrayAlias) {
			return Definition{}, ErrInvalid
		}
	}
	// The renderer prints Go's <nil> for JSON null; Mustache treats it as empty.
	model = emptyNulls(model)
	if compiled[0].alias != "" {
		model = wrapContext(model, compiled[0].alias, compiled[0].arrayAlias)
	}
	remaining := MaxOutputBytes
	render := func(template *mustache.Template) (string, error) {
		out := limitedWriter{remaining: remaining}
		err := template.FRender(&out, model)
		if err != nil || out.err != nil {
			return "", ErrInvalid
		}
		remaining -= out.Len()
		return out.String(), nil
	}
	var result Definition
	if result.Subject, err = render(compiled[0].render); err != nil {
		return Definition{}, err
	}
	if result.Text, err = render(compiled[1].render); err != nil {
		return Definition{}, err
	}
	if result.HTML, err = render(compiled[2].render); err != nil {
		return Definition{}, err
	}
	if result.Subject == "" || len(result.Subject) > 4096 || !httpguts.ValidHeaderFieldValue(result.Subject) {
		return Definition{}, ErrInvalid
	}
	return result, nil
}

func parseTemplateModel(raw json.RawMessage) (any, int, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if err := qa.ValidateStrictJSON(context.Background(), raw, maxModelBytes); err != nil {
		return nil, 0, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var model any
	if decoder.Decode(&model) != nil {
		return nil, 0, ErrInvalid
	}
	if _, ok := model.(map[string]any); !ok {
		return nil, 0, ErrInvalid
	}
	nodes, largestArray := 0, 1
	if !validModel(model, 0, &nodes, &largestArray) {
		return nil, 0, ErrInvalid
	}
	return model, largestArray, nil
}

func emptyNulls(value any) any {
	switch value := value.(type) {
	case nil:
		return ""
	case map[string]any:
		for key, child := range value {
			value[key] = emptyNulls(child)
		}
	case []any:
		for index, child := range value {
			value[index] = emptyNulls(child)
		}
	}
	return value
}

func validModel(value any, depth int, nodes, largestArray *int) bool {
	*nodes++
	if depth > maxModelDepth || *nodes > maxModelNodes {
		return false
	}
	switch value := value.(type) {
	case string:
		return len(value) <= maxStringBytes
	case map[string]any:
		for key, child := range value {
			if len(key) > 256 || !validModel(child, depth+1, nodes, largestArray) {
				return false
			}
		}
	case []any:
		if len(value) > maxArrayItems {
			return false
		}
		if len(value) > *largestArray {
			*largestArray = len(value)
		}
		for _, child := range value {
			if !validModel(child, depth+1, nodes, largestArray) {
				return false
			}
		}
	}
	return true
}

// Conservative work estimate prevents nested array sections from amplifying small inputs.
func boundedWork(tags []mustache.Tag, multiplier, largestArray int, work *int, helpers map[string]templateHelper, indexed bool) bool {
	for _, tag := range tags {
		if multiplier > maxRenderWork-*work {
			return false
		}
		*work += multiplier
		if tag.Type() == mustache.Section || tag.Type() == mustache.InvertedSection {
			nextMultiplier := multiplier
			helper, explicit := helpers[tag.Name()]
			// An object context or inverted section renders at most once;
			// other positive sections may iterate over the largest array.
			if tag.Type() == mustache.Section && (!explicit || helper.kind != "with") {
				if multiplier > maxRenderWork/largestArray {
					return false
				}
				nextMultiplier *= largestArray
			}
			// Indexed loops render an extra private section for each item.
			if indexed && explicit && helper.kind == "each" && tag.Type() == mustache.Section {
				if nextMultiplier > maxRenderWork-*work {
					return false
				}
				*work += nextMultiplier
			}
			if !boundedWork(tag.Tags(), nextMultiplier, largestArray, work, helpers, indexed) {
				return false
			}
		}
	}
	return true
}

// The renderer ignores some writer errors, so retain the first error explicitly.
type limitedWriter struct {
	strings.Builder
	remaining int
	err       error
}

func (w *limitedWriter) Write(data []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(data) > w.remaining-w.Len() {
		w.err = io.ErrShortWrite
		return 0, w.err
	}
	return w.Builder.Write(data)
}

func (w *limitedWriter) WriteString(value string) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(value) > w.remaining-w.Len() {
		w.err = io.ErrShortWrite
		return 0, w.err
	}
	return w.Builder.WriteString(value)
}
