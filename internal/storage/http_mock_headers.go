package storage

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
	"golang.org/x/net/http/httpguts"
)

const (
	maxHTTPMockHeaders     = 32
	maxHTTPMockHeaderBytes = 8192
	maxHTTPMockHeaderJSON  = 64 << 10
	// Cap Max-Age roughly to common browser persistence limits (~400 days).
	maxHTTPMockCookieMaxAge = 400 * 24 * 60 * 60
	devLabSessionCookieName = "messagepit_session"
)

// HTTPMockHeader is one custom response header; repeated names are allowed.
type HTTPMockHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func validateHTTPMockHeaders(headers []HTTPMockHeader) error {
	if len(headers) > maxHTTPMockHeaders {
		return ErrInvalidHTTPMock
	}
	total := 0
	for _, header := range headers {
		total += len(header.Name) + len(header.Value)
		name := strings.ToLower(header.Name)
		if len(header.Name) > 128 || len(header.Value) > 4096 || total > maxHTTPMockHeaderBytes ||
			!httpguts.ValidHeaderFieldName(header.Name) || !utf8.ValidString(header.Value) || !httpguts.ValidHeaderFieldValue(header.Value) ||
			strings.ContainsFunc(header.Value, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }) || reservedHTTPMockHeader(name) {
			return ErrInvalidHTTPMock
		}
		if name == "set-cookie" && validateHTTPMockSetCookie(header.Value) != nil {
			return ErrInvalidHTTPMock
		}
	}
	return nil
}

func reservedHTTPMockHeader(name string) bool {
	if strings.HasPrefix(name, "proxy-") || strings.HasPrefix(name, "access-control-") || strings.HasPrefix(name, "x-mim-devlab-") {
		return true
	}
	switch name {
	case "content-type", "content-length", "transfer-encoding", "trailer", "connection", "keep-alive", "te", "upgrade", "host", "set-cookie2", "strict-transport-security", "clear-site-data", "alt-svc":
		return true
	default:
		return false
	}
}

// validateHTTPMockSetCookie accepts host-only Set-Cookie values for synthetic
// application cookies. Domain is rejected so mocks cannot widen cookie scope;
// callers must still use an isolated hostname because host-only cookies are
// shared across ports on the same host.
func validateHTTPMockSetCookie(value string) error {
	cookie, err := http.ParseSetCookie(value)
	if err != nil || cookie == nil || cookie.Valid() != nil || len(cookie.Unparsed) > 0 {
		return ErrInvalidHTTPMock
	}
	if strings.EqualFold(cookie.Name, devLabSessionCookieName) || cookie.Domain != "" {
		return ErrInvalidHTTPMock
	}
	if cookie.MaxAge > maxHTTPMockCookieMaxAge {
		return ErrInvalidHTTPMock
	}
	if cookie.SameSite == http.SameSiteNoneMode && !cookie.Secure {
		return ErrInvalidHTTPMock
	}
	if cookie.Partitioned && !cookie.Secure {
		return ErrInvalidHTTPMock
	}
	if strings.HasPrefix(cookie.Name, "__Host-") && (!cookie.Secure || cookie.Path != "/" || cookie.Domain != "") {
		return ErrInvalidHTTPMock
	}
	if strings.HasPrefix(cookie.Name, "__Secure-") && !cookie.Secure {
		return ErrInvalidHTTPMock
	}
	return nil
}

// ParseHTTPMockHeaders rejects ambiguous JSON before decoding response headers.
func ParseHTTPMockHeaders(data []byte) ([]HTTPMockHeader, error) {
	if len(data) > maxHTTPMockHeaderJSON || !utf8.Valid(data) || !qa.ValidJSONSurrogates(data) {
		return nil, ErrInvalidHTTPMock
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
		return nil, ErrInvalidHTTPMock
	}
	headers := []HTTPMockHeader{}
	for decoder.More() {
		if len(headers) >= maxHTTPMockHeaders {
			return nil, ErrInvalidHTTPMock
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
			return nil, ErrInvalidHTTPMock
		}
		var header HTTPMockHeader
		seen := map[string]bool{}
		for decoder.More() {
			token, err := decoder.Token()
			name, ok := token.(string)
			if err != nil || !ok || seen[name] || name != "name" && name != "value" {
				return nil, ErrInvalidHTTPMock
			}
			seen[name] = true
			var value *string
			if err := decoder.Decode(&value); err != nil || value == nil {
				return nil, ErrInvalidHTTPMock
			}
			if name == "name" {
				header.Name = *value
			} else {
				header.Value = *value
			}
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim('}') || !seen["name"] || !seen["value"] {
			return nil, ErrInvalidHTTPMock
		}
		headers = append(headers, header)
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
		return nil, ErrInvalidHTTPMock
	}
	if _, err := decoder.Token(); err != io.EOF || validateHTTPMockHeaders(headers) != nil {
		return nil, ErrInvalidHTTPMock
	}
	return headers, nil
}

func httpMockHeadersJSON(headers []HTTPMockHeader) string {
	if headers == nil {
		headers = []HTTPMockHeader{}
	}
	data, _ := json.Marshal(headers)
	return string(data)
}

func storedHTTPMockHeaders(data string) ([]HTTPMockHeader, error) {
	headers, err := ParseHTTPMockHeaders([]byte(data))
	if err != nil || httpMockHeadersJSON(headers) != data {
		return nil, ErrUnreadableHTTPMock
	}
	return headers, nil
}
