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
	"github.com/gorilla/mux"
)

type httpMockFields struct {
	Method      string                   `json:"method"`
	Path        string                   `json:"path"`
	Status      int                      `json:"status"`
	ContentType string                   `json:"content_type"`
	Body        string                   `json:"body"`
	Headers     []storage.HTTPMockHeader `json:"headers"`
}

func (fields httpMockFields) rule() storage.HTTPMockRule {
	return storage.HTTPMockRule{Method: fields.Method, Path: fields.Path, Status: fields.Status, ContentType: fields.ContentType, Body: fields.Body, Headers: fields.Headers}
}

// EnvironmentHTTPMocks lists or creates exact-match HTTP mock rules.
func EnvironmentHTTPMocks(w http.ResponseWriter, r *http.Request) {
	permission := access.ReadMessages
	if r.Method == http.MethodPost {
		permission = access.WriteMessages
	}
	environment, ok := environmentForRequest(w, r, permission)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		rules, err := storage.ListHTTPMockRules(r.Context(), environment.ID)
		if err != nil {
			groupError(w, err)
			return
		}
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Rules []storage.HTTPMockRule `json:"rules"`
		}{rules})
		return
	}
	var input httpMockFields
	if !decodeHTTPMockJSON(w, r, &input, false) {
		return
	}
	rule, err := storage.CreateHTTPMockRule(r.Context(), environment.ID, input.rule())
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, struct {
		Rule storage.HTTPMockRule `json:"rule"`
	}{rule})
}

// UpdateEnvironmentHTTPMock replaces an owned rule if its expected contents match.
func UpdateEnvironmentHTTPMock(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	var input struct {
		Rule     *httpMockFields `json:"rule"`
		Expected *httpMockFields `json:"expected"`
	}
	if !decodeHTTPMockJSON(w, r, &input, true) {
		return
	}
	if input.Rule == nil || input.Expected == nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	rule, err := storage.UpdateHTTPMockRule(r.Context(), environment.ID, mux.Vars(r)["rule"], input.Rule.rule(), input.Expected.rule())
	if err != nil {
		groupError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	groupJSON(w, http.StatusOK, struct {
		Rule storage.HTTPMockRule `json:"rule"`
	}{rule})
}

// Mock bodies must round-trip without ambiguous fields or replacement characters.
func decodeHTTPMockJSON(w http.ResponseWriter, r *http.Request, target any, update bool) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	invalid := func() bool {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return false
	}
	if err != nil || !utf8.Valid(data) || !qa.ValidJSONSurrogates(data) || !validHTTPMockObject(data, update, false) {
		return invalid()
	}
	if err := json.Unmarshal(data, target); err != nil {
		return invalid()
	}
	return true
}

func validHTTPMockObject(data []byte, update, complete bool) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return false
		}
		if update {
			if name != "rule" && name != "expected" {
				return false
			}
		} else {
			switch name {
			case "method", "path", "status", "content_type", "body", "headers":
			default:
				return false
			}
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return false
		}
		if complete && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return false
		}
		if !update && name == "headers" {
			if _, err := storage.ParseHTTPMockHeaders(value); err != nil {
				return false
			}
		}
		if update && !validHTTPMockObject(value, false, name == "expected") {
			return false
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return false
	}
	if complete && (!seen["method"] || !seen["path"] || !seen["status"] || !seen["content_type"] || !seen["body"]) {
		return false
	}
	return true
}

// DeleteEnvironmentHTTPMock removes an owned rule.
func DeleteEnvironmentHTTPMock(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	if err := storage.DeleteHTTPMockRule(r.Context(), environment.ID, mux.Vars(r)["rule"]); err != nil {
		groupError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
