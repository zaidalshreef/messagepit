package qa

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// smsDomainCode reads a conservative subset of the domain-bound SMS footer.
// The hostname is only checked for syntax; its ownership is not verified.
func smsDomainCode(text string) (string, error) {
	remaining := text
	for {
		end := strings.IndexAny(remaining, "\r\n")
		line := remaining
		if end >= 0 {
			line = remaining[:end]
			skip := 1
			if remaining[end] == '\r' && end+1 < len(remaining) && remaining[end+1] == '\n' {
				skip++
			}
			remaining = remaining[end+skip:]
		}
		candidate := strings.TrimLeftFunc(line, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) || unicode.IsMark(r)
		})
		if looksLikeSMSDomainFooter(candidate) {
			if end >= 0 || len(candidate) != len(line) {
				return "", ErrUnsupportedFormat
			}
			return parseSMSDomainCode(candidate)
		}
		if end < 0 {
			return "", ErrNoCode
		}
	}
}

func looksLikeSMSDomainFooter(line string) bool {
	if !strings.HasPrefix(line, "@") {
		return false
	}
	if strings.Contains(line, "#") {
		return true
	}
	separator := strings.IndexAny(line, " \t")
	if separator < 0 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(strings.TrimLeft(line[separator:], " \t"))
	return unicode.Is(unicode.Nd, first)
}

func parseSMSDomainCode(line string) (string, error) {
	host, rest, ok := strings.Cut(line[1:], " ")
	if !ok || !validSMSDomainToken(host) || !strings.HasPrefix(rest, "#") {
		return "", ErrUnsupportedFormat
	}
	code, embedded, hasEmbedded := strings.Cut(rest[1:], " ")
	if hasEmbedded && (len(embedded) < 2 || (embedded[0] != '@' && embedded[0] != '%') || !validSMSDomainToken(embedded[1:])) {
		return "", ErrUnsupportedFormat
	}
	if length := utf8.RuneCountInString(code); length < 4 || length > 10 {
		return "", ErrUnsupportedFormat
	}
	for _, digit := range code {
		if !unicode.Is(unicode.Nd, digit) {
			return "", ErrUnsupportedFormat
		}
	}
	normalized, ok := normalizeCode(code)
	if !ok {
		return "", ErrUnsupportedCode
	}
	return normalized, nil
}

func validSMSDomainToken(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
