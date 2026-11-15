package mailtemplate

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The existing Mustache renderer looks up names through parent contexts. These
// wrappers expose the current value so this.property can stay in its own scope.
const currentContextMethod = "Dctx"
const indexedArrayMethod = "Darr"
const contextOriginalKey = "\x00devlab_original"
const indexFrameValue = "@devlab_value"
const indexFrameIndex = "@devlab_index"

type contextObject map[string]any
type contextArray []any
type contextString string
type contextBool bool
type contextNumber json.Number
type contextInt64 int64
type contextFloat64 float64

func (value contextObject) Dctx() any  { return value }
func (value contextArray) Dctx() any   { return value }
func (value contextString) Dctx() any  { return value }
func (value contextBool) Dctx() any    { return value }
func (value contextNumber) Dctx() any  { return value }
func (value contextInt64) Dctx() any   { return value }
func (value contextFloat64) Dctx() any { return value }

// Only explicit loops use Darr. A private frame holds the index, followed by a
// one-item section containing the unchanged value (including false and null).
func (value contextArray) Darr() []any {
	items := make([]any, len(value))
	for index, item := range value {
		items[index] = map[string]any{indexFrameValue: []any{item}, indexFrameIndex: contextInt64(index)}
	}
	return items
}

// An empty result prevents lookup from falling back to a parent array when the
// current value is null or is a different type.
func (value contextObject) Darr() []any  { return nil }
func (value contextString) Darr() []any  { return nil }
func (value contextBool) Darr() []any    { return nil }
func (value contextNumber) Darr() []any  { return nil }
func (value contextInt64) Darr() []any   { return nil }
func (value contextFloat64) Darr() []any { return nil }

// Format keeps object and array interpolation identical to the original data.
// Unlike a zero-argument String method, Format cannot shadow a JSON field.
func (value contextObject) Format(out fmt.State, _ rune) { fmt.Fprint(out, value[contextOriginalKey]) }
func (value contextArray) Format(out fmt.State, _ rune)  { fmt.Fprint(out, unwrapContext(value)) }

// Preserve the json.Number methods already available to existing templates.
func (value contextNumber) String() contextString { return contextString(value) }
func (value contextNumber) Float64() (contextFloat64, error) {
	result, err := json.Number(value).Float64()
	return contextFloat64(result), err
}
func (value contextNumber) Int64() (contextInt64, error) {
	result, err := json.Number(value).Int64()
	return contextInt64(result), err
}

func wrapContext(value any, alias, arrayAlias string) any {
	switch item := value.(type) {
	case map[string]any:
		wrapped := make(contextObject, len(item)+3)
		var reserved, reservedArray any
		var hasReserved, hasReservedArray bool
		for key, child := range item {
			// At-sign names cannot occur in supported model paths. Do not let a
			// model key shadow the loop's private frame through parent lookup.
			if key == indexFrameValue || key == indexFrameIndex {
				continue
			}
			value := wrapContext(child, alias, arrayAlias)
			wrapped[key] = value
			switch key {
			case currentContextMethod:
				reserved, hasReserved = value, true
			case indexedArrayMethod:
				reservedArray, hasReservedArray = value, true
			}
		}
		if hasReserved {
			wrapped[alias] = reserved
		}
		if hasReservedArray {
			wrapped[arrayAlias] = reservedArray
		}
		wrapped[contextOriginalKey] = item
		return wrapped
	case []any:
		wrapped := make(contextArray, len(item))
		for index, child := range item {
			wrapped[index] = wrapContext(child, alias, arrayAlias)
		}
		return wrapped
	case string:
		return contextString(item)
	case bool:
		return contextBool(item)
	case json.Number:
		return contextNumber(item)
	default:
		return value
	}
}

func unwrapContext(value any) any {
	switch item := value.(type) {
	case contextObject:
		return item[contextOriginalKey]
	case contextArray:
		values := make([]any, len(item))
		for index, child := range item {
			values[index] = unwrapContext(child)
		}
		return values
	case contextString:
		return string(item)
	case contextBool:
		return bool(item)
	case contextNumber:
		return json.Number(item)
	default:
		return item
	}
}

// Pick names absent from the source to preserve application fields named
// Dctx or Darr and the original tag-length limits.
func contextAliases(definition Definition) (string, string) {
	return contextAliasesForSources([]string{definition.Subject, definition.Text, definition.HTML})
}

func contextAliasesForSources(sources []string) (string, string) {
	used := make(map[string]bool)
	for _, source := range sources {
		for i := 0; i+4 <= len(source); i++ {
			if source[i] == 'Q' && aliasByte(source[i+1]) && aliasByte(source[i+2]) && aliasByte(source[i+3]) {
				used[source[i:i+4]] = true
			}
		}
	}
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	first := ""
	for i := range alphabet {
		for j := range alphabet {
			for k := range alphabet {
				candidate := string([]byte{'Q', alphabet[i], alphabet[j], alphabet[k]})
				if !used[candidate] {
					if first == "" {
						first = candidate
					} else {
						return first, candidate
					}
				}
			}
		}
	}
	return "", ""
}

func aliasByte(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func usesLoopIndex(source string) bool {
	for len(source) > 0 {
		start := strings.Index(source, "{{")
		if start < 0 {
			return false
		}
		source = source[start+2:]
		if strings.HasPrefix(source, "{") {
			source = source[1:]
		}
		end := strings.Index(source, "}}")
		if end < 0 {
			return false
		}
		tag := strings.TrimSpace(source[:end])
		if strings.HasPrefix(tag, "&") {
			tag = strings.TrimSpace(tag[1:])
		}
		if tag == "@index" {
			return true
		}
		source = source[end+2:]
	}
	return false
}

// Existing templates need no wrapping unless an explicit helper uses a
// current-property path. Legacy this fields outside helpers are unchanged.
func usesCurrentProperty(source string) bool {
	var stack []bool
	loopDepth := 0
	for len(source) > 0 {
		start := strings.Index(source, "{{")
		if start < 0 {
			return false
		}
		source = source[start:]
		open, close := 2, "}}"
		if strings.HasPrefix(source, "{{{") {
			open, close = 3, "}}}"
		}
		end := strings.Index(source[open:], close)
		if end < 0 {
			return false
		}
		end += open
		tag := strings.TrimSpace(source[open:end])
		source = source[end+len(close):]
		if tag == "" || tag[0] == '!' {
			continue
		}
		if open == 2 && (tag[0] == '#' || tag[0] == '^') {
			name := strings.TrimSpace(tag[1:])
			parts := strings.Fields(name)
			helper := tag[0] == '#' && len(parts) > 1 && (parts[0] == "each" || parts[0] == "with")
			if helper && strings.HasPrefix(parts[1], "this.") || loopDepth > 0 && strings.HasPrefix(name, "this.") {
				return true
			}
			stack = append(stack, helper)
			if helper {
				loopDepth++
			}
			continue
		}
		if open == 2 && tag[0] == '/' {
			if len(stack) > 0 {
				if stack[len(stack)-1] {
					loopDepth--
				}
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if open == 2 && tag[0] == '&' {
			tag = strings.TrimSpace(tag[1:])
		}
		if loopDepth > 0 && strings.HasPrefix(tag, "this.") {
			return true
		}
	}
	return false
}

func rewriteContextPath(name, alias, arrayAlias string, current bool) string {
	if alias == "" || name == "." {
		return name
	}
	parts := strings.Split(name, ".")
	for index, part := range parts {
		if part == currentContextMethod {
			parts[index] = alias
		} else if part == indexedArrayMethod {
			parts[index] = arrayAlias
		}
	}
	if current && len(parts) > 1 && parts[0] == "this" {
		parts[0] = currentContextMethod
	}
	return strings.Join(parts, ".")
}
