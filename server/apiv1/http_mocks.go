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
	var input struct {
		Method      string `json:"method"`
		Path        string `json:"path"`
		Status      int    `json:"status"`
		ContentType string `json:"content_type"`
		Body        string `json:"body"`
	}
	if !decodeHTTPMockJSON(w, r, &input) {
		return
	}
	rule, err := storage.CreateHTTPMockRule(r.Context(), environment.ID, storage.HTTPMockRule{
		Method: input.Method, Path: input.Path, Status: input.Status, ContentType: input.ContentType, Body: input.Body,
	})
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, struct {
		Rule storage.HTTPMockRule `json:"rule"`
	}{rule})
}

// Mock bodies must round-trip without ambiguous fields or replacement characters.
func decodeHTTPMockJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	invalid := func() bool {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return false
	}
	if err != nil || !utf8.Valid(data) || !qa.ValidJSONSurrogates(data) {
		return invalid()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return invalid()
	}
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return invalid()
		}
		switch name {
		case "method", "path", "status", "content_type", "body":
		default:
			return invalid()
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return invalid()
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return invalid()
	}
	if _, err := decoder.Token(); err != io.EOF {
		return invalid()
	}
	if err := json.Unmarshal(data, target); err != nil {
		return invalid()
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
