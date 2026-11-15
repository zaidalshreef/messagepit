package mailtemplate

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/cbroglie/mustache"
)

type templateSection struct {
	name       string
	path       string
	renderPath string
	marker     string
	otherwise  bool
	current    bool
	indexed    bool
}

type templateHelper struct {
	path string
	kind string
}

// expandTemplateHelpers maps explicit array and object helpers to Mustache sections.
// A second template retains private markers so data can be checked before rendering.
func expandTemplateHelpers(source, alias, arrayAlias string, indexed bool) (string, string, map[string]templateHelper, error) {
	var rendered, validation strings.Builder
	var stack []templateSection
	helpers := make(map[string]templateHelper)
	loopDepth, contextDepth := 0, 0
	original := source
	lineStart, scanned := 0, 0
	for len(source) > 0 {
		start := strings.Index(source, "{{")
		if start < 0 {
			rendered.WriteString(source)
			validation.WriteString(source)
			break
		}
		prefix := source[:start]
		position := len(original) - len(source) + start
		if newline := strings.LastIndex(original[scanned:position], "\n"); newline >= 0 {
			lineStart = scanned + newline + 1
		}
		scanned = position
		indent := original[lineStart:position]
		source = source[start:]
		open, close := 2, "}}"
		if strings.HasPrefix(source, "{{{") {
			open, close = 3, "}}}"
		}
		end := strings.Index(source[open:], close)
		if end < 0 {
			return "", "", nil, ErrInvalid
		}
		end += open
		token := source[:end+len(close)]
		tag := strings.TrimSpace(source[open:end])
		source = source[end+len(close):]
		if tag == "" {
			return "", "", nil, ErrInvalid
		}
		trailing, standalone := standaloneSuffix(source)
		standalone = standalone && strings.Trim(indent, " \t") == ""
		// A private value section must close on its own line before an
		// originally standalone loop closing tag, so whitespace is unchanged.
		if indexed && standalone && open == 2 && tag[0] == '/' && len(stack) > 0 && stack[len(stack)-1].indexed && !stack[len(stack)-1].otherwise {
			rendered.WriteString(prefix[:len(prefix)-len(indent)])
			rendered.WriteString("{{/" + indexFrameValue + "}}\n")
			rendered.WriteString(indent)
		} else {
			rendered.WriteString(prefix)
		}
		validation.WriteString(prefix)
		// These names are generated internally and cannot be named by templates.
		if tag[0] != '!' && (strings.Contains(tag, indexFrameValue) || strings.Contains(tag, indexFrameIndex)) {
			return "", "", nil, ErrInvalid
		}
		if open == 2 && tag == "else" && contextDepth > 0 {
			if len(stack) == 0 || stack[len(stack)-1].marker == "" || stack[len(stack)-1].otherwise {
				return "", "", nil, ErrInvalid
			}
			section := &stack[len(stack)-1]
			section.otherwise = true
			separator := ""
			if standalone {
				// Keep generated close and inverse tags on separate standalone
				// lines so the original else line contributes no whitespace.
				separator = "\n" + indent
			}
			if section.indexed {
				rendered.WriteString("{{/" + indexFrameValue + "}}" + separator)
			}
			rendered.WriteString("{{/" + section.renderPath + "}}" + separator + "{{^" + section.renderPath + "}}")
			validation.WriteString("{{/" + section.marker + "}}" + separator + "{{^" + section.marker + "}}")
			continue
		}
		if open == 2 && (tag[0] == '#' || tag[0] == '^') {
			name := strings.TrimSpace(tag[1:])
			section := templateSection{name: name}
			parts := strings.Fields(name)
			if tag[0] == '#' && len(parts) > 1 && (parts[0] == "each" || parts[0] == "with") {
				if len(parts) != 2 || !validTagName(parts[1]) {
					return "", "", nil, ErrInvalid
				}
				path := parts[1]
				if path == "this" {
					path = "."
				} else {
					path = rewriteContextPath(path, alias, arrayAlias, true)
				}
				renderPath := path
				indexedLoop := indexed && parts[0] == "each"
				if indexedLoop {
					if path == "." {
						renderPath = indexedArrayMethod
					} else {
						renderPath += "." + indexedArrayMethod
					}
				}
				section = templateSection{name: parts[0], path: path, renderPath: renderPath, marker: "@devlab_loop_" + strconv.Itoa(len(helpers)), indexed: indexedLoop}
				helpers[section.marker] = templateHelper{path: section.path, kind: parts[0]}
				contextDepth++
				if parts[0] == "each" {
					loopDepth++
				}
				rendered.WriteString("{{#" + section.renderPath + "}}")
				if indexedLoop {
					if standalone {
						rendered.WriteString(source[:trailing])
						validation.WriteString("{{#" + section.marker + "}}")
						validation.WriteString(source[:trailing])
						source = source[trailing:]
						rendered.WriteString("{{#" + indexFrameValue + "}}\n")
					} else {
						rendered.WriteString("{{#" + indexFrameValue + "}}")
						validation.WriteString("{{#" + section.marker + "}}")
					}
				} else {
					validation.WriteString("{{#" + section.marker + "}}")
				}
			} else if contextDepth > 0 && name == "this" {
				section.current = true
				current := "{{" + string(tag[0]) + ".}}"
				rendered.WriteString(current)
				validation.WriteString(current)
			} else {
				path := rewriteContextPath(name, alias, arrayAlias, contextDepth > 0)
				if path != name {
					section.path = path
					token = "{{" + string(tag[0]) + path + "}}"
				}
				rendered.WriteString(token)
				validation.WriteString(token)
			}
			stack = append(stack, section)
			continue
		}
		if open == 2 && tag[0] == '/' {
			if len(stack) == 0 || strings.TrimSpace(tag[1:]) != stack[len(stack)-1].name {
				return "", "", nil, ErrInvalid
			}
			section := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if section.marker != "" {
				contextDepth--
				if section.name == "each" {
					loopDepth--
				}
				if section.indexed && !section.otherwise && !standalone {
					rendered.WriteString("{{/" + indexFrameValue + "}}")
				}
				rendered.WriteString("{{/" + section.renderPath + "}}")
				validation.WriteString("{{/" + section.marker + "}}")
			} else if section.current {
				rendered.WriteString("{{/.}}")
				validation.WriteString("{{/.}}")
			} else if section.path != "" {
				rendered.WriteString("{{/" + section.path + "}}")
				validation.WriteString("{{/" + section.path + "}}")
			} else {
				rendered.WriteString(token)
				validation.WriteString(token)
			}
			continue
		}
		if contextDepth > 0 {
			if loopDepth > 0 && indexed && tag == "@index" {
				if open == 3 {
					token = "{{{" + indexFrameIndex + "}}}"
				} else {
					token = "{{" + indexFrameIndex + "}}"
				}
			} else if loopDepth > 0 && indexed && open == 2 && tag[0] == '&' && strings.TrimSpace(tag[1:]) == "@index" {
				token = "{{&" + indexFrameIndex + "}}"
			} else if tag == "this" {
				if open == 3 {
					token = "{{{.}}}"
				} else {
					token = "{{.}}"
				}
			} else if open == 2 && tag[0] == '&' && strings.TrimSpace(tag[1:]) == "this" {
				token = "{{&.}}"
			}
		}
		// Comments are left untouched. All other variable paths preserve a
		// user's Dctx field via the private alias, and this.x anchors at Dctx.
		if alias != "" && tag[0] != '!' {
			prefix, name := "", tag
			if open == 2 && tag[0] == '&' {
				prefix, name = "&", strings.TrimSpace(tag[1:])
			}
			if name != "this" {
				path := rewriteContextPath(name, alias, arrayAlias, contextDepth > 0)
				if path != name {
					if open == 3 {
						token = "{{{" + path + "}}}"
					} else {
						token = "{{" + prefix + path + "}}"
					}
				}
			}
		}
		rendered.WriteString(token)
		validation.WriteString(token)
	}
	if len(stack) != 0 {
		return "", "", nil, ErrInvalid
	}
	return rendered.String(), validation.String(), helpers, nil
}

// Match the Mustache parser's standalone suffix rules, retaining the original
// newline when inserting an internal section around an indexed loop item.
func standaloneSuffix(source string) (int, bool) {
	if source == "" {
		return 0, true
	}
	i := 0
	for i < len(source) && (source[i] == ' ' || source[i] == '\t') {
		i++
	}
	if i < len(source) && source[i] == '\n' {
		return i + 1, true
	}
	if i+1 < len(source) && source[i] == '\r' && source[i+1] == '\n' {
		return i + 2, true
	}
	return 0, false
}

// validHelperInputs follows active sections and rejects invalid helper data before rendering.
func validHelperInputs(tags []mustache.Tag, contexts []any, helpers map[string]templateHelper, alias, arrayAlias string) bool {
	for _, tag := range tags {
		if tag.Type() == mustache.Variable {
			continue
		}
		children := tag.Tags()
		helper, explicit := helpers[tag.Name()]
		nested := containsTemplateHelper(children, helpers)
		if !explicit && !nested {
			continue
		}
		path := tag.Name()
		if explicit {
			path = helper.path
		}
		value, found := loopLookup(contexts, path, alias, arrayAlias)
		if explicit && helper.kind == "with" {
			if found && value != nil {
				if _, ok := value.(map[string]any); !ok {
					return false
				}
			}
			active := found && value != nil
			if tag.Type() == mustache.InvertedSection {
				if !active && nested && !validHelperInputs(children, append([]any{contexts[0]}, contexts...), helpers, alias, arrayAlias) {
					return false
				}
			} else if active && nested && !validHelperInputs(children, append([]any{value}, contexts...), helpers, alias, arrayAlias) {
				return false
			}
			continue
		}
		if explicit {
			var items []any
			if found && value != nil {
				var ok bool
				items, ok = value.([]any)
				if !ok {
					return false
				}
			}
			if tag.Type() == mustache.InvertedSection {
				if len(items) == 0 && nested && !validHelperInputs(children, append([]any{contexts[0]}, contexts...), helpers, alias, arrayAlias) {
					return false
				}
			} else if nested {
				for _, item := range items {
					if !validHelperInputs(children, append([]any{item}, contexts...), helpers, alias, arrayAlias) {
						return false
					}
				}
			}
			continue
		}
		truthy := found && loopTruthy(value)
		if tag.Type() == mustache.InvertedSection {
			if !truthy && !validHelperInputs(children, append([]any{contexts[0]}, contexts...), helpers, alias, arrayAlias) {
				return false
			}
			continue
		}
		if !truthy {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				if !validHelperInputs(children, append([]any{item}, contexts...), helpers, alias, arrayAlias) {
					return false
				}
			}
		} else if !validHelperInputs(children, append([]any{value}, contexts...), helpers, alias, arrayAlias) {
			return false
		}
	}
	return true
}

func containsTemplateHelper(tags []mustache.Tag, helpers map[string]templateHelper) bool {
	for _, tag := range tags {
		if tag.Type() == mustache.Variable {
			continue
		}
		if _, ok := helpers[tag.Name()]; ok || containsTemplateHelper(tag.Tags(), helpers) {
			return true
		}
	}
	return false
}

func loopLookup(contexts []any, name, alias, arrayAlias string) (any, bool) {
	if name == "." {
		return contexts[0], true
	}
	parts := strings.Split(name, ".")
	var value any
	var found bool
	if alias != "" && parts[0] == currentContextMethod {
		value, found = contexts[0], true
	} else {
		first := parts[0]
		if alias != "" && first == alias {
			first = currentContextMethod
		} else if arrayAlias != "" && first == arrayAlias {
			first = indexedArrayMethod
		}
		for _, context := range contexts {
			value, found = loopField(context, first)
			if found {
				break
			}
		}
	}
	for _, part := range parts[1:] {
		if !found {
			break
		}
		if alias != "" && part == alias {
			part = currentContextMethod
		} else if arrayAlias != "" && part == arrayAlias {
			part = indexedArrayMethod
		}
		value, found = loopField(value, part)
	}
	return value, found
}

func loopField(value any, name string) (any, bool) {
	switch value := value.(type) {
	case map[string]any:
		item, ok := value[name]
		return item, ok
	case json.Number:
		// The existing renderer can resolve exported methods on JSON numbers.
		switch name {
		case "String":
			return value.String(), true
		case "Float64":
			item, _ := value.Float64()
			return item, true
		case "Int64":
			item, _ := value.Int64()
			return item, true
		}
	}
	return nil, false
}

func loopTruthy(value any) bool {
	switch value := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(value) != ""
	case json.Number:
		return strings.TrimSpace(value.String()) != ""
	case []any:
		return len(value) != 0
	default:
		return !reflect.ValueOf(value).IsZero()
	}
}
