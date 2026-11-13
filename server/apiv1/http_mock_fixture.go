package apiv1

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

const maxHTTPMockFixtureBytes = 12 << 20

// Bound concurrent fixture serialization and import parsing in one process.
var httpMockFixtureSlots = make(chan struct{}, 2)

type httpMockFixture struct {
	Version int              `json:"version"`
	Rules   []httpMockFields `json:"rules"`
}

// EnvironmentHTTPMockFixture exports or atomically imports portable mock rules.
func EnvironmentHTTPMockFixture(w http.ResponseWriter, r *http.Request) {
	permission := access.ReadMessages
	if r.Method == http.MethodPost {
		permission = access.WriteMessages
	}
	environment, ok := environmentForRequest(w, r, permission)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	select {
	case httpMockFixtureSlots <- struct{}{}:
		defer func() { <-httpMockFixtureSlots }()
	default:
		if !currentEnvironmentIdentity(r.Context(), environment.ID, permission) {
			http.NotFound(w, r)
			return
		}
		if _, ok := environmentForRequest(w, r, permission); !ok {
			return
		}
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Mock fixture is busy; retry the request", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		rules, err := storage.ListHTTPMockRules(r.Context(), environment.ID)
		if err != nil {
			groupError(w, err)
			return
		}
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		fixture := httpMockFixture{Version: 1, Rules: make([]httpMockFields, 0, len(rules))}
		for _, rule := range rules {
			fixture.Rules = append(fixture.Rules, httpMockFields{Method: rule.Method, Path: rule.Path, Status: rule.Status, ContentType: rule.ContentType, Body: rule.Body, Headers: rule.Headers})
		}
		groupJSON(w, http.StatusOK, fixture)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHTTPMockFixtureBytes))
	if err != nil || !utf8.Valid(data) || !qa.ValidJSONSurrogates(data) {
		http.Error(w, "Invalid mock fixture", http.StatusBadRequest)
		return
	}
	rules, valid := parseHTTPMockFixture(data)
	if !valid {
		http.Error(w, "Invalid mock fixture", http.StatusBadRequest)
		return
	}
	if err := storage.ImportHTTPMockRules(r.Context(), environment.ID, rules); err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, struct {
		Imported int `json:"imported"`
	}{Imported: len(rules)})
}

func parseHTTPMockFixture(data []byte) ([]storage.HTTPMockRule, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, false
	}
	seen := map[string]bool{}
	var rules []storage.HTTPMockRule
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] || name != "version" && name != "rules" {
			return nil, false
		}
		seen[name] = true
		if name == "version" {
			var version int
			if err := decoder.Decode(&version); err != nil || version != 1 {
				return nil, false
			}
			continue
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
			return nil, false
		}
		for decoder.More() {
			if len(rules) >= storage.MaxHTTPMockRules {
				return nil, false
			}
			var raw json.RawMessage
			if err := decoder.Decode(&raw); err != nil || !validHTTPMockObject(raw, false, true) {
				return nil, false
			}
			var fields httpMockFields
			if err := json.Unmarshal(raw, &fields); err != nil {
				return nil, false
			}
			rules = append(rules, fields.rule())
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
			return nil, false
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') || !seen["version"] || !seen["rules"] {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return rules, true
}
