package linkcheck

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gorilla/css/scanner"
)

// extractCSSAddresses tokenizes embedded CSS without fetching any resources.
// A malformed or unsupported URL marks this source as incompletely inspected.
func extractCSSAddresses(source string) ([]string, bool) {
	var addresses []string
	lexer := scanner.New(source)
	incomplete := false
	for {
		token := lexer.Next()
		switch token.Type {
		case scanner.TokenEOF:
			return addresses, incomplete
		case scanner.TokenError:
			return addresses, true
		case scanner.TokenURI:
			open := strings.IndexByte(token.Value, '(')
			if open < 0 || !strings.HasSuffix(token.Value, ")") {
				incomplete = true
				continue
			}
			if value, ok := cssURLValue(token.Value[open+1 : len(token.Value)-1]); !ok {
				incomplete = true
			} else if isWebAddress(value) {
				addresses = append(addresses, value)
			}
		case scanner.TokenFunction:
			name, ok := decodeCSSEscapes(strings.TrimSuffix(token.Value, "("), true)
			if !ok || !strings.EqualFold(name, "url") {
				continue
			}
			var raw strings.Builder
			closed := false
			for !closed {
				part := lexer.Next()
				if part.Type == scanner.TokenEOF || part.Type == scanner.TokenError {
					return addresses, true
				}
				// Nested functions cannot be an unquoted URL. Stop this source
				// instead of repeatedly scanning an adversarial unclosed value.
				if part.Type == scanner.TokenFunction || part.Type == scanner.TokenURI {
					return addresses, true
				}
				if part.Type == scanner.TokenChar && part.Value == ")" {
					closed = true
				} else {
					raw.WriteString(part.Value)
				}
			}
			if value, ok := cssURLValue(raw.String()); !ok {
				incomplete = true
			} else if isWebAddress(value) {
				addresses = append(addresses, value)
			}
		}
	}
}

func cssURLValue(value string) (string, bool) {
	value = trimCSSURLWhitespace(value)
	quoted := len(value) > 0 && (value[0] == '\'' || value[0] == '"')
	if quoted {
		if len(value) < 2 || value[len(value)-1] != value[0] {
			return "", false
		}
		// The URL must contain one quoted string, not adjacent strings or
		// additional unescaped tokens between its opening and closing quotes.
		for i := 1; i < len(value)-1; i++ {
			if value[i] == '\\' {
				i++
			} else if value[i] == value[0] {
				return "", false
			}
		}
		value = value[1 : len(value)-1]
	}
	return decodeCSSEscapes(value, quoted)
}

// Only unescaped trailing whitespace is CSS padding. An odd run of
// backslashes immediately before whitespace makes that byte part of the URL.
func trimCSSURLWhitespace(value string) string {
	value = strings.TrimLeft(value, " \t\n\r\f")
	end := len(value)
	for end > 0 && htmlSpace(value[end-1]) {
		slashes := 0
		for i := end - 2; i >= 0 && value[i] == '\\'; i-- {
			slashes++
		}
		if slashes%2 != 0 {
			break
		}
		end--
	}
	return value[:end]
}

// decodeCSSEscapes handles CSS hexadecimal escapes and escaped characters.
func decodeCSSEscapes(value string, quoted bool) (string, bool) {
	var result strings.Builder
	for i := 0; i < len(value); {
		if value[i] != '\\' {
			char, size := utf8.DecodeRuneInString(value[i:])
			if char == utf8.RuneError && size == 1 || !quoted && (htmlSpace(value[i]) || strings.ContainsRune("\"'()", char)) {
				return "", false
			}
			result.WriteRune(char)
			i += size
			continue
		}
		i++
		if i == len(value) {
			return "", false
		}
		if value[i] == '\n' || value[i] == '\r' || value[i] == '\f' {
			if !quoted {
				return "", false
			}
			if value[i] == '\r' && i+1 < len(value) && value[i+1] == '\n' {
				i++
			}
			i++
			continue
		}
		start := i
		for i < len(value) && i-start < 6 && isHexDigit(value[i]) {
			i++
		}
		if i > start {
			code, _ := strconv.ParseUint(value[start:i], 16, 32)
			char := rune(code)
			if char == 0 || !utf8.ValidRune(char) {
				char = utf8.RuneError
			}
			result.WriteRune(char)
			if i < len(value) && htmlSpace(value[i]) {
				if value[i] == '\r' && i+1 < len(value) && value[i+1] == '\n' {
					i++
				}
				i++
			}
			continue
		}
		char, size := utf8.DecodeRuneInString(value[i:])
		if char == utf8.RuneError && size == 1 {
			return "", false
		}
		result.WriteRune(char)
		i += size
	}
	return result.String(), true
}

func isHexDigit(char byte) bool {
	return char >= '0' && char <= '9' || char >= 'a' && char <= 'f' || char >= 'A' && char <= 'F'
}
