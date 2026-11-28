package storage

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"strings"
	"unicode/utf8"
)

const (
	// MaxHTTPMockScenarios bounds sequential response steps on one rule.
	MaxHTTPMockScenarios = 16
	// MaxHTTPMockCallCount bounds the durable per-rule match counter.
	MaxHTTPMockCallCount    = 1_000_000_000
	maxHTTPMockScenarioJSON = 256 << 10
)

// HTTPMockScenario is one ordered response step for a stateful mock rule.
type HTTPMockScenario struct {
	Status      int              `json:"status"`
	ContentType string           `json:"content_type"`
	Body        string           `json:"body"`
	Headers     []HTTPMockHeader `json:"headers"`
	DelayMS     int              `json:"delay_ms"`
}

func validateHTTPMockScenarios(scenarios []HTTPMockScenario) error {
	if scenarios == nil {
		return nil
	}
	if len(scenarios) == 1 || len(scenarios) > MaxHTTPMockScenarios {
		return ErrInvalidHTTPMock
	}
	for i := range scenarios {
		if err := validateHTTPMockScenario(&scenarios[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateHTTPMockScenario(step *HTTPMockScenario) error {
	if step.Status < 200 || step.Status > 599 || len(step.Body) > 4096 || !utf8.ValidString(step.Body) ||
		((step.Status == 204 || step.Status == 205 || step.Status == 304) && step.Body != "") ||
		step.DelayMS < 0 || step.DelayMS > MaxHTTPMockDelayMS {
		return ErrInvalidHTTPMock
	}
	if len(step.ContentType) > 256 || strings.ContainsAny(step.ContentType, "\r\n") {
		return ErrInvalidHTTPMock
	}
	mediaType, params, err := mime.ParseMediaType(step.ContentType)
	if err != nil || !strings.Contains(mediaType, "/") {
		return ErrInvalidHTTPMock
	}
	step.ContentType = mime.FormatMediaType(mediaType, params)
	if len(step.ContentType) > 256 {
		return ErrInvalidHTTPMock
	}
	if validateHTTPMockHeaders(step.Headers) != nil {
		return ErrInvalidHTTPMock
	}
	if step.Headers == nil {
		step.Headers = []HTTPMockHeader{}
	}
	if validateHTTPMockTemplates(step.Body, step.Headers) != nil {
		return ErrInvalidHTTPMock
	}
	return nil
}

// ParseHTTPMockScenarios rejects ambiguous JSON before decoding response steps.
func ParseHTTPMockScenarios(data []byte) ([]HTTPMockScenario, error) {
	if len(data) > maxHTTPMockScenarioJSON || !utf8.Valid(data) {
		return nil, ErrInvalidHTTPMock
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, ErrInvalidHTTPMock
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('[') {
		return nil, ErrInvalidHTTPMock
	}
	scenarios := []HTTPMockScenario{}
	for decoder.More() {
		if len(scenarios) >= MaxHTTPMockScenarios {
			return nil, ErrInvalidHTTPMock
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, ErrInvalidHTTPMock
		}
		step, err := parseHTTPMockScenarioObject(raw)
		if err != nil {
			return nil, err
		}
		scenarios = append(scenarios, step)
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
		return nil, ErrInvalidHTTPMock
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalidHTTPMock
	}
	if validateHTTPMockScenarios(scenarios) != nil {
		return nil, ErrInvalidHTTPMock
	}
	return scenarios, nil
}

func parseHTTPMockScenarioObject(data []byte) (HTTPMockScenario, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return HTTPMockScenario{}, ErrInvalidHTTPMock
	}
	seen := map[string]bool{}
	var step HTTPMockScenario
	var haveBody bool
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return HTTPMockScenario{}, ErrInvalidHTTPMock
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return HTTPMockScenario{}, ErrInvalidHTTPMock
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return HTTPMockScenario{}, ErrInvalidHTTPMock
		}
		switch name {
		case "status":
			if err := json.Unmarshal(value, &step.Status); err != nil {
				return HTTPMockScenario{}, ErrInvalidHTTPMock
			}
		case "content_type":
			if err := json.Unmarshal(value, &step.ContentType); err != nil {
				return HTTPMockScenario{}, ErrInvalidHTTPMock
			}
		case "body":
			if err := json.Unmarshal(value, &step.Body); err != nil {
				return HTTPMockScenario{}, ErrInvalidHTTPMock
			}
			haveBody = true
		case "headers":
			headers, err := ParseHTTPMockHeaders(value)
			if err != nil {
				return HTTPMockScenario{}, ErrInvalidHTTPMock
			}
			step.Headers = headers
		case "delay_ms":
			if err := json.Unmarshal(value, &step.DelayMS); err != nil {
				return HTTPMockScenario{}, ErrInvalidHTTPMock
			}
		default:
			return HTTPMockScenario{}, ErrInvalidHTTPMock
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return HTTPMockScenario{}, ErrInvalidHTTPMock
	}
	if _, err := decoder.Token(); err != io.EOF {
		return HTTPMockScenario{}, ErrInvalidHTTPMock
	}
	if !seen["status"] || !seen["content_type"] || !haveBody {
		return HTTPMockScenario{}, ErrInvalidHTTPMock
	}
	if step.Headers == nil {
		step.Headers = []HTTPMockHeader{}
	}
	return step, nil
}

func httpMockScenariosJSON(scenarios []HTTPMockScenario) string {
	if scenarios == nil {
		scenarios = []HTTPMockScenario{}
	}
	data, _ := json.Marshal(scenarios)
	return string(data)
}

func storedHTTPMockScenarios(data string) ([]HTTPMockScenario, error) {
	scenarios, err := ParseHTTPMockScenarios([]byte(data))
	if err != nil {
		return nil, ErrUnreadableHTTPMock
	}
	return scenarios, nil
}

func httpMockPrimaryMatchesScenario(rule *HTTPMockRule, step HTTPMockScenario) bool {
	return rule.Status == step.Status && rule.ContentType == step.ContentType && rule.Body == step.Body &&
		rule.DelayMS == step.DelayMS && httpMockHeadersJSON(rule.Headers) == httpMockHeadersJSON(step.Headers)
}

func selectHTTPMockResponse(rule HTTPMockRule) HTTPMockResponse {
	if len(rule.Scenarios) == 0 {
		return HTTPMockResponse{
			Status: rule.Status, ContentType: rule.ContentType, Body: rule.Body,
			Headers: rule.Headers, DelayMS: rule.DelayMS,
		}
	}
	idx := rule.CallCount
	if idx >= len(rule.Scenarios) {
		idx = len(rule.Scenarios) - 1
	}
	step := rule.Scenarios[idx]
	return HTTPMockResponse{
		Status: step.Status, ContentType: step.ContentType, Body: step.Body,
		Headers: step.Headers, DelayMS: step.DelayMS,
	}
}

func nextHTTPMockCallCount(current int) int {
	if current >= MaxHTTPMockCallCount {
		return MaxHTTPMockCallCount
	}
	return current + 1
}
