package mailtemplate

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/cbroglie/mustache"
)

type templateSection struct {
	name      string
	path      string
	marker    string
	otherwise bool
	current   bool
}

// expandArrayLoops maps explicit array loops to ordinary Mustache sections.
// A second template retains private markers so data can be checked before rendering.
func expandArrayLoops(source, alias string) (string, string, map[string]string, error) {
	var rendered, validation strings.Builder
	var stack []templateSection
	loops := make(map[string]string)
	loopDepth := 0
	for len(source) > 0 {
		start := strings.Index(source, "{{")
		if start < 0 {
			rendered.WriteString(source)
			validation.WriteString(source)
			break
		}
		rendered.WriteString(source[:start])
		validation.WriteString(source[:start])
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
		if open == 2 && tag == "else" && loopDepth > 0 {
			if len(stack) == 0 || stack[len(stack)-1].marker == "" || stack[len(stack)-1].otherwise {
				return "", "", nil, ErrInvalid
			}
			section := &stack[len(stack)-1]
			section.otherwise = true
			rendered.WriteString("{{/" + section.path + "}}{{^" + section.path + "}}")
			validation.WriteString("{{/" + section.marker + "}}{{^" + section.marker + "}}")
			continue
		}
		if open == 2 && (tag[0] == '#' || tag[0] == '^') {
			name := strings.TrimSpace(tag[1:])
			section := templateSection{name: name}
			parts := strings.Fields(name)
			if tag[0] == '#' && len(parts) > 1 && parts[0] == "each" {
				if len(parts) != 2 || !validTagName(parts[1]) {
					return "", "", nil, ErrInvalid
				}
				path := parts[1]
				if path == "this" {
					path = "."
				} else {
					path = rewriteContextPath(path, alias, true)
				}
				section = templateSection{name: "each", path: path, marker: "@devlab_loop_" + strconv.Itoa(len(loops))}
				loops[section.marker] = section.path
				loopDepth++
				rendered.WriteString("{{#" + section.path + "}}")
				validation.WriteString("{{#" + section.marker + "}}")
			} else if loopDepth > 0 && name == "this" {
				section.current = true
				current := "{{" + string(tag[0]) + ".}}"
				rendered.WriteString(current)
				validation.WriteString(current)
			} else {
				path := rewriteContextPath(name, alias, loopDepth > 0)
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
				loopDepth--
				rendered.WriteString("{{/" + section.path + "}}")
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
		if loopDepth > 0 {
			if tag == "this" {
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
				path := rewriteContextPath(name, alias, loopDepth > 0)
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
	return rendered.String(), validation.String(), loops, nil
}

// validArrayLoops follows the same active sections and context lookup as the
// renderer, rejecting a present non-array before any message is rendered.
func validArrayLoops(tags []mustache.Tag, contexts []any, loops map[string]string, alias string) bool {
	for _, tag := range tags {
		if tag.Type() == mustache.Variable {
			continue
		}
		children := tag.Tags()
		path, loop := loops[tag.Name()]
		nested := containsArrayLoop(children, loops)
		if !loop && !nested {
			continue
		}
		if !loop {
			path = tag.Name()
		}
		value, found := loopLookup(contexts, path, alias)
		if loop {
			var items []any
			if found && value != nil {
				var ok bool
				items, ok = value.([]any)
				if !ok {
					return false
				}
			}
			if tag.Type() == mustache.InvertedSection {
				if len(items) == 0 && nested && !validArrayLoops(children, append([]any{contexts[0]}, contexts...), loops, alias) {
					return false
				}
			} else if nested {
				for _, item := range items {
					if !validArrayLoops(children, append([]any{item}, contexts...), loops, alias) {
						return false
					}
				}
			}
			continue
		}
		truthy := found && loopTruthy(value)
		if tag.Type() == mustache.InvertedSection {
			if !truthy && !validArrayLoops(children, append([]any{contexts[0]}, contexts...), loops, alias) {
				return false
			}
			continue
		}
		if !truthy {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				if !validArrayLoops(children, append([]any{item}, contexts...), loops, alias) {
					return false
				}
			}
		} else if !validArrayLoops(children, append([]any{value}, contexts...), loops, alias) {
			return false
		}
	}
	return true
}

func containsArrayLoop(tags []mustache.Tag, loops map[string]string) bool {
	for _, tag := range tags {
		if tag.Type() == mustache.Variable {
			continue
		}
		if _, ok := loops[tag.Name()]; ok || containsArrayLoop(tag.Tags(), loops) {
			return true
		}
	}
	return false
}

func loopLookup(contexts []any, name, alias string) (any, bool) {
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
