// Package webhookd implements the HTTP webhook capture server.
package webhookd

import (
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

// CaptureHandler is a catch-all HTTP handler that captures incoming requests.
func CaptureHandler(w http.ResponseWriter, r *http.Request) {
	// Respond to CORS preflight without storing anything.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "*")
	// Authorization is not covered by the CORS header wildcard.
	w.Header().Set("Access-Control-Allow-Headers", "*, Authorization")

	if r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	environmentID := ""
	var captureToken storage.ServiceToken
	if config.WorkspaceEnabled() {
		token, err := serviceauth.Bearer(r)
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			http.Error(w, message, status)
			return
		}
		captureToken = token
		environmentID = token.EnvironmentID
		if !storage.ValidCorrelationID(r.Header.Get(storage.CorrelationHeader)) {
			http.Error(w, "invalid correlation ID", http.StatusBadRequest)
			return
		}
	}

	body, readErr := io.ReadAll(io.LimitReader(r.Body, storage.MaxWebhookBodyBytes+1))
	_ = r.Body.Close()
	if environmentID != "" {
		if readErr != nil {
			http.Error(w, "unable to read request body", http.StatusBadRequest)
			return
		}
		if len(body) > storage.MaxWebhookBodyBytes {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
	} else if len(body) > storage.MaxWebhookBodyBytes {
		body = body[:storage.MaxWebhookBodyBytes]
	}

	contentType := r.Header.Get("Content-Type")
	if i := strings.Index(contentType, ";"); i != -1 {
		contentType = strings.TrimSpace(contentType[:i])
	}

	sourceIP, _, _ := net.SplitHostPort(r.RemoteAddr)

	headers := make(map[string][]string, len(r.Header))
	maps.Copy(headers, r.Header)
	if environmentID != "" {
		storage.RedactWebhookCredentialHeaders(headers)
	}

	var err error
	var mock *storage.HTTPMockResponse
	if environmentID != "" {
		if config.OpenWorkspace {
			_, mock, err = storage.StoreWebhookWithMock(r.Context(), environmentID, r.Method, r.URL.Path, r.URL.RawQuery, headers, body, contentType, sourceIP)
		} else {
			_, mock, err = storage.StoreServiceWebhookWithMock(r.Context(), captureToken, r.Method, r.URL.Path, r.URL.RawQuery, headers, body, contentType, sourceIP)
		}
	} else {
		_, err = storage.StoreWebhook(r.Method, r.URL.Path, r.URL.RawQuery, headers, body, contentType, sourceIP)
	}
	if err != nil {
		if errors.Is(err, storage.ErrInvalidToken) {
			status, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
			http.Error(w, message, status)
			return
		}
		logger.Log().Errorf("[webhookd] failed to store webhook: %s", err.Error())
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if mock != nil {
		w.Header().Set("X-MIM-DevLab-Mock", "matched")
		w.Header().Set("Content-Type", mock.ContentType)
		if len(mock.Headers) > 0 {
			exposed := []string{"X-MIM-DevLab-Mock"}
			seen := map[string]bool{"x-mim-devlab-mock": true}
			for _, header := range mock.Headers {
				w.Header().Add(header.Name, header.Value)
				name := strings.ToLower(header.Name)
				if !seen[name] {
					exposed = append(exposed, header.Name)
					seen[name] = true
				}
			}
			w.Header().Set("Access-Control-Expose-Headers", strings.Join(exposed, ", "))
		}
		w.WriteHeader(mock.Status)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, mock.Body)
		}
		return
	}
	w.WriteHeader(http.StatusOK)
}
