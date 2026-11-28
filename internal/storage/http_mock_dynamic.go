package storage

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	maxHTTPMockPlaceholders   = 64
	maxHTTPMockBodyBytes      = 4096
	maxHTTPMockQueryKeyBytes  = 128
	maxHTTPMockHeaderKeyBytes = 128
)

// HTTPMockRequestView is the request data available to response templates.
type HTTPMockRequestView struct {
	Method  string
	Path    string
	Query   string
	Headers map[string][]string
}

// validateHTTPMockTemplates rejects unknown or malformed placeholders and
// forbids templates inside Set-Cookie values.
func validateHTTPMockTemplates(body string, headers []HTTPMockHeader) error {
	if _, err := renderHTTPMockText(body, HTTPMockRequestView{}, true); err != nil {
		return err
	}
	for _, header := range headers {
		if strings.EqualFold(header.Name, "Set-Cookie") {
			if strings.Contains(header.Value, "{{") {
				return ErrInvalidHTTPMock
			}
			continue
		}
		if _, err := renderHTTPMockText(header.Value, HTTPMockRequestView{}, true); err != nil {
			return err
		}
	}
	return nil
}

// RenderHTTPMockResponse expands request placeholders in the body and ordinary
// header values. Set-Cookie values stay literal. Expansion that exceeds body or
// header limits returns ErrInvalidHTTPMock so callers can fail closed.
func RenderHTTPMockResponse(body string, headers []HTTPMockHeader, req HTTPMockRequestView) (string, []HTTPMockHeader, error) {
	renderedBody, err := renderHTTPMockText(body, req, false)
	if err != nil {
		return "", nil, err
	}
	if len(renderedBody) > maxHTTPMockBodyBytes || !utf8.ValidString(renderedBody) {
		return "", nil, ErrInvalidHTTPMock
	}
	if len(headers) == 0 {
		return renderedBody, headers, nil
	}
	out := make([]HTTPMockHeader, len(headers))
	total := 0
	for i, header := range headers {
		value := header.Value
		if !strings.EqualFold(header.Name, "Set-Cookie") {
			value, err = renderHTTPMockText(header.Value, req, false)
			if err != nil {
				return "", nil, err
			}
		}
		if len(value) > 4096 || !utf8.ValidString(value) ||
			strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 && r != '\t' }) {
			return "", nil, ErrInvalidHTTPMock
		}
		total += len(header.Name) + len(value)
		if total > maxHTTPMockHeaderBytes {
			return "", nil, ErrInvalidHTTPMock
		}
		out[i] = HTTPMockHeader{Name: header.Name, Value: value}
	}
	return renderedBody, out, nil
}

func renderHTTPMockText(template string, req HTTPMockRequestView, validateOnly bool) (string, error) {
	if !strings.Contains(template, "{{") {
		return template, nil
	}
	var b strings.Builder
	b.Grow(len(template))
	count := 0
	remaining := template
	for {
		start := strings.Index(remaining, "{{")
		if start < 0 {
			b.WriteString(remaining)
			return b.String(), nil
		}
		b.WriteString(remaining[:start])
		remaining = remaining[start+2:]
		end := strings.Index(remaining, "}}")
		if end < 0 || strings.Contains(remaining[:end], "{{") {
			return "", ErrInvalidHTTPMock
		}
		expr := remaining[:end]
		remaining = remaining[end+2:]
		count++
		if count > maxHTTPMockPlaceholders {
			return "", ErrInvalidHTTPMock
		}
		value, err := httpMockPlaceholderValue(expr, req, validateOnly)
		if err != nil {
			return "", err
		}
		b.WriteString(value)
	}
}

func httpMockPlaceholderValue(expr string, req HTTPMockRequestView, validateOnly bool) (string, error) {
	switch expr {
	case "request.method":
		if validateOnly {
			return "", nil
		}
		return req.Method, nil
	case "request.path":
		if validateOnly {
			return "", nil
		}
		return req.Path, nil
	case "request.query":
		if validateOnly {
			return "", nil
		}
		return req.Query, nil
	}
	if key, ok := strings.CutPrefix(expr, "request.query."); ok {
		if !validHTTPMockQueryKey(key) {
			return "", ErrInvalidHTTPMock
		}
		if validateOnly {
			return "", nil
		}
		values, err := url.ParseQuery(req.Query)
		if err != nil {
			return "", nil
		}
		return values.Get(key), nil
	}
	if name, ok := strings.CutPrefix(expr, "request.header."); ok {
		if !validHTTPMockHeaderKey(name) {
			return "", ErrInvalidHTTPMock
		}
		if validateOnly {
			return "", nil
		}
		for header, values := range req.Headers {
			if strings.EqualFold(header, name) && len(values) > 0 {
				return values[0], nil
			}
		}
		return "", nil
	}
	return "", ErrInvalidHTTPMock
}

func validHTTPMockQueryKey(key string) bool {
	if len(key) == 0 || len(key) > maxHTTPMockQueryKeyBytes {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-', c == '.':
		default:
			return false
		}
	}
	return true
}

func validHTTPMockHeaderKey(name string) bool {
	if len(name) == 0 || len(name) > maxHTTPMockHeaderKeyBytes {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '!', c == '#', c == '$', c == '%', c == '&', c == '\'', c == '*',
			c == '+', c == '-', c == '.', c == '^', c == '_', c == '`', c == '|', c == '~':
		default:
			return false
		}
	}
	return true
}
