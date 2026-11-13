// Package oursms captures the SMS request shape observed in Senaei's QA client.
package oursms

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

const (
	maxRequestBytes = 1 << 20
	maxDestinations = 100
	maxAddressBytes = 128
)

type messageRequest struct {
	Source       string   `json:"src"`
	Destinations []string `json:"dests"`
	Body         string   `json:"body"`
	Priority     *int     `json:"priority"`
}

// CreateMessage captures an environment-scoped SMS batch. It does not send SMS.
func CreateMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !config.WorkspaceEnabled() {
		mailadapter.JSONError(w, http.StatusServiceUnavailable, "a project workspace is required")
		return
	}
	token, err := serviceauth.Bearer(r)
	if err != nil {
		status, message := serviceauth.CaptureError(err)
		mailadapter.JSONError(w, status, message)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		mailadapter.JSONError(w, http.StatusUnsupportedMediaType, "application/json is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	var message messageRequest
	if err := decoder.Decode(&message); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeDecodeError(w, err)
		return
	}
	source, valid := normalizeAddress(message.Source)
	if !valid || strings.TrimSpace(message.Body) == "" || len(message.Destinations) == 0 || len(message.Destinations) > maxDestinations {
		mailadapter.JSONError(w, http.StatusBadRequest, "invalid SMS fields")
		return
	}
	for i, destination := range message.Destinations {
		normalized, valid := normalizeAddress(destination)
		if !valid {
			mailadapter.JSONError(w, http.StatusBadRequest, "invalid SMS destination")
			return
		}
		message.Destinations[i] = normalized
	}
	correlationID := r.Header.Get(storage.CorrelationHeader)
	if !storage.ValidCorrelationID(correlationID) {
		mailadapter.JSONError(w, http.StatusBadRequest, "invalid correlation ID")
		return
	}
	var ids []string
	if config.OpenWorkspace {
		ids, err = storage.StoreSMSBatchInEnvironment(r.Context(), token.EnvironmentID, source, message.Destinations, message.Body, correlationID)
	} else {
		ids, err = storage.StoreServiceSMSBatch(r.Context(), token, source, message.Destinations, message.Body, correlationID)
	}
	if err != nil {
		if errors.Is(err, storage.ErrInvalidToken) {
			status, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
			mailadapter.JSONError(w, status, message)
			return
		}
		mailadapter.JSONError(w, http.StatusInternalServerError, "unable to capture SMS")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(struct {
		Accepted int `json:"accepted"`
	}{Accepted: len(ids)})
}

func normalizeAddress(value string) (string, bool) {
	for _, character := range value {
		if unicode.IsControl(character) {
			return "", false
		}
	}
	value = strings.TrimSpace(value)
	return value, value != "" && len(value) <= maxAddressBytes
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		mailadapter.JSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	mailadapter.JSONError(w, http.StatusBadRequest, "invalid JSON")
}
