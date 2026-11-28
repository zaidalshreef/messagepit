package storage

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
	"golang.org/x/net/http/httpguts"
)

const (
	// MaxHTTPMockQueryMatchers bounds equals matchers on the request query.
	MaxHTTPMockQueryMatchers = 8
	// MaxHTTPMockHeaderMatchers bounds equals matchers on ordinary request headers.
	MaxHTTPMockHeaderMatchers = 8
	maxHTTPMockMatcherValue   = 1024
	maxHTTPMockMatcherJSON    = 16 << 10
)

// HTTPMockMatcher is one required name=value equals check.
type HTTPMockMatcher struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// HTTPMockMatchers is the canonical request filter stored with a mock rule.
// Empty query and header lists match any request for the rule's method and path.
type HTTPMockMatchers struct {
	Query  []HTTPMockMatcher `json:"query"`
	Header []HTTPMockMatcher `json:"header"`
}

func emptyHTTPMockMatchers() HTTPMockMatchers {
	return HTTPMockMatchers{Query: []HTTPMockMatcher{}, Header: []HTTPMockMatcher{}}
}

func httpMockMatchersEmpty(m HTTPMockMatchers) bool {
	return len(m.Query) == 0 && len(m.Header) == 0
}

func httpMockMatchersSpecificity(m HTTPMockMatchers) int {
	return len(m.Query) + len(m.Header)
}

func validateHTTPMockMatchers(m *HTTPMockMatchers) error {
	if m == nil {
		return nil
	}
	if len(m.Query) > MaxHTTPMockQueryMatchers || len(m.Header) > MaxHTTPMockHeaderMatchers {
		return ErrInvalidHTTPMock
	}
	seenQuery := map[string]bool{}
	for i := range m.Query {
		name := m.Query[i].Name
		value := m.Query[i].Value
		if !validHTTPMockQueryKey(name) || len(value) > maxHTTPMockMatcherValue || !utf8.ValidString(value) ||
			strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 }) || seenQuery[name] {
			return ErrInvalidHTTPMock
		}
		seenQuery[name] = true
	}
	seenHeader := map[string]bool{}
	for i := range m.Header {
		name := m.Header[i].Name
		value := m.Header[i].Value
		lower := strings.ToLower(name)
		if len(name) == 0 || len(name) > maxHTTPMockHeaderKeyBytes || !httpguts.ValidHeaderFieldName(name) ||
			!validHTTPMockHeaderKey(name) || reservedHTTPMockRequestMatcherHeader(lower) ||
			len(value) > maxHTTPMockMatcherValue || !utf8.ValidString(value) || !httpguts.ValidHeaderFieldValue(value) ||
			strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 && r != '\t' }) || seenHeader[lower] {
			return ErrInvalidHTTPMock
		}
		seenHeader[lower] = true
		m.Header[i].Name = name
	}
	canonicalizeHTTPMockMatchers(m)
	if len(httpMockMatchersJSON(*m)) > maxHTTPMockMatcherJSON {
		return ErrInvalidHTTPMock
	}
	return nil
}

func reservedHTTPMockRequestMatcherHeader(name string) bool {
	switch name {
	case "cookie", "host", "authorization", "proxy-authorization":
		return true
	default:
		return false
	}
}

func canonicalizeHTTPMockMatchers(m *HTTPMockMatchers) {
	if m.Query == nil {
		m.Query = []HTTPMockMatcher{}
	}
	if m.Header == nil {
		m.Header = []HTTPMockMatcher{}
	}
	sort.SliceStable(m.Query, func(i, j int) bool {
		if m.Query[i].Name != m.Query[j].Name {
			return m.Query[i].Name < m.Query[j].Name
		}
		return m.Query[i].Value < m.Query[j].Value
	})
	sort.SliceStable(m.Header, func(i, j int) bool {
		li, lj := strings.ToLower(m.Header[i].Name), strings.ToLower(m.Header[j].Name)
		if li != lj {
			return li < lj
		}
		return m.Header[i].Value < m.Header[j].Value
	})
}

// ParseHTTPMockMatchers rejects ambiguous JSON before decoding request matchers.
func ParseHTTPMockMatchers(data []byte) (HTTPMockMatchers, error) {
	if len(data) > maxHTTPMockMatcherJSON || !utf8.Valid(data) || !qa.ValidJSONSurrogates(data) {
		return HTTPMockMatchers{}, ErrInvalidHTTPMock
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return HTTPMockMatchers{}, ErrInvalidHTTPMock
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return HTTPMockMatchers{}, ErrInvalidHTTPMock
	}
	seen := map[string]bool{}
	out := emptyHTTPMockMatchers()
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return HTTPMockMatchers{}, ErrInvalidHTTPMock
		}
		seen[name] = true
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return HTTPMockMatchers{}, ErrInvalidHTTPMock
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return HTTPMockMatchers{}, ErrInvalidHTTPMock
		}
		switch name {
		case "query":
			matchers, err := parseHTTPMockMatcherList(raw, MaxHTTPMockQueryMatchers)
			if err != nil {
				return HTTPMockMatchers{}, err
			}
			out.Query = matchers
		case "header":
			matchers, err := parseHTTPMockMatcherList(raw, MaxHTTPMockHeaderMatchers)
			if err != nil {
				return HTTPMockMatchers{}, err
			}
			out.Header = matchers
		default:
			return HTTPMockMatchers{}, ErrInvalidHTTPMock
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return HTTPMockMatchers{}, ErrInvalidHTTPMock
	}
	if _, err := decoder.Token(); err != io.EOF {
		return HTTPMockMatchers{}, ErrInvalidHTTPMock
	}
	if validateHTTPMockMatchers(&out) != nil {
		return HTTPMockMatchers{}, ErrInvalidHTTPMock
	}
	return out, nil
}

func parseHTTPMockMatcherList(data []byte, limit int) ([]HTTPMockMatcher, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
		return nil, ErrInvalidHTTPMock
	}
	list := []HTTPMockMatcher{}
	for decoder.More() {
		if len(list) >= limit {
			return nil, ErrInvalidHTTPMock
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
			return nil, ErrInvalidHTTPMock
		}
		var matcher HTTPMockMatcher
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
				matcher.Name = *value
			} else {
				matcher.Value = *value
			}
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim('}') || !seen["name"] || !seen["value"] {
			return nil, ErrInvalidHTTPMock
		}
		list = append(list, matcher)
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
		return nil, ErrInvalidHTTPMock
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalidHTTPMock
	}
	return list, nil
}

func httpMockMatchersJSON(m HTTPMockMatchers) string {
	if m.Query == nil {
		m.Query = []HTTPMockMatcher{}
	}
	if m.Header == nil {
		m.Header = []HTTPMockMatcher{}
	}
	data, _ := json.Marshal(m)
	return string(data)
}

func storedHTTPMockMatchers(data string) (HTTPMockMatchers, error) {
	matchers, err := ParseHTTPMockMatchers([]byte(data))
	if err != nil || httpMockMatchersJSON(matchers) != data {
		return HTTPMockMatchers{}, ErrUnreadableHTTPMock
	}
	return matchers, nil
}

func httpMockMatchersMatch(m HTTPMockMatchers, query string, headers map[string][]string) bool {
	if !httpMockMatchersEmpty(m) {
		values, err := url.ParseQuery(query)
		if err != nil {
			return false
		}
		for _, matcher := range m.Query {
			if values.Get(matcher.Name) != matcher.Value {
				return false
			}
		}
		for _, matcher := range m.Header {
			found := false
			for name, vals := range headers {
				if strings.EqualFold(name, matcher.Name) && len(vals) > 0 && vals[0] == matcher.Value {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

// selectMatchingHTTPMockRule picks one rule among method+path candidates.
// Precedence: most matchers first, then earliest Created, then lowest ID.
func selectMatchingHTTPMockRule(rules []HTTPMockRule, query string, headers map[string][]string) *HTTPMockRule {
	var best *HTTPMockRule
	bestScore := -1
	for i := range rules {
		rule := &rules[i]
		if !httpMockMatchersMatch(rule.Matchers, query, headers) {
			continue
		}
		score := httpMockMatchersSpecificity(rule.Matchers)
		if best == nil || score > bestScore ||
			score == bestScore && (rule.Created.Before(best.Created) ||
				rule.Created.Equal(best.Created) && rule.ID < best.ID) {
			best = rule
			bestScore = score
		}
	}
	return best
}
