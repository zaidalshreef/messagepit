// Package oursms captures the SMS request shapes observed in selected MIM clients.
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
	token, ok := prepareSMSRequest(w, r, serviceauth.Bearer)
	if !ok {
		return
	}
	var message messageRequest
	if !decodeSMSRequest(w, r, &message) {
		return
	}
	source, valid := normalizeAddress(message.Source)
	if !valid {
		mailadapter.JSONError(w, http.StatusBadRequest, "invalid SMS fields")
		return
	}
	captureSMSBatch(w, r, token, source, message.Destinations, message.Body)
}

func prepareSMSRequest(w http.ResponseWriter, r *http.Request, authenticate func(*http.Request) (storage.ServiceToken, error)) (storage.ServiceToken, bool) {
	if r.Method != http.MethodPost {
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return storage.ServiceToken{}, false
	}
	if !config.WorkspaceEnabled() {
		mailadapter.JSONError(w, http.StatusServiceUnavailable, "a project workspace is required")
		return storage.ServiceToken{}, false
	}
	token, err := authenticate(r)
	if err != nil {
		status, message := serviceauth.CaptureError(err)
		mailadapter.JSONError(w, status, message)
		return storage.ServiceToken{}, false
	}
	return token, true
}

func decodeSMSRequest(w http.ResponseWriter, r *http.Request, message any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		mailadapter.JSONError(w, http.StatusUnsupportedMediaType, "application/json is required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(message); err != nil {
		writeDecodeError(w, err)
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeDecodeError(w, err)
		return false
	}
	return true
}

func captureSMSBatch(w http.ResponseWriter, r *http.Request, token storage.ServiceToken, source string, destinations []string, body string) {
	if strings.TrimSpace(body) == "" || len(destinations) == 0 || len(destinations) > maxDestinations {
		mailadapter.JSONError(w, http.StatusBadRequest, "invalid SMS fields")
		return
	}
	for i, destination := range destinations {
		normalized, valid := normalizeAddress(destination)
		if !valid {
			mailadapter.JSONError(w, http.StatusBadRequest, "invalid SMS destination")
			return
		}
		destinations[i] = normalized
	}
	correlationID := r.Header.Get(storage.CorrelationHeader)
	if !storage.ValidCorrelationID(correlationID) {
		mailadapter.JSONError(w, http.StatusBadRequest, "invalid correlation ID")
		return
	}
	var ids []string
	var err error
	if config.OpenWorkspace {
		ids, err = storage.StoreSMSBatchInEnvironment(r.Context(), token.EnvironmentID, source, destinations, body, correlationID)
	} else {
		ids, err = storage.StoreServiceSMSBatch(r.Context(), token, source, destinations, body, correlationID)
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
