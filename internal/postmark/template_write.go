package postmark

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// withClientTemplateWrite applies the same write credential and resource bounds
// to all mutations. The storage transaction rechecks the trusted principal.
func withClientTemplateWrite(w http.ResponseWriter, r *http.Request, busy string, write func(storage.ServiceToken, *http.Request)) {
	w.Header().Set("Cache-Control", "no-store")
	if templateReadStopped(w, r) {
		return
	}
	if !validTokenHeaders(r.Header.Values(tokenHeader)) {
		reject(w, http.StatusUnauthorized, 10, "Invalid service credential or environment")
		return
	}
	if !config.WorkspaceEnabled() {
		if _, err := readCredential(r); err != nil {
			reject(w, http.StatusUnauthorized, 10, "Invalid service credential or environment")
		} else {
			reject(w, http.StatusNotFound, 1101, "Template store unavailable")
		}
		return
	}
	token, err := serviceauth.Header(r, tokenHeader)
	if err != nil {
		status, _ := serviceauth.CaptureError(err)
		reject(w, status, 10, "Invalid service credential or environment")
		return
	}
	if values := r.Header.Values(tokenHeader); len(values) == 1 && strings.EqualFold(values[0], testToken) {
		reject(w, http.StatusUnprocessableEntity, 300, "The test token cannot be used with a template")
		return
	}
	select {
	case outboundReadSlots <- struct{}{}:
		defer func() { <-outboundReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, busy)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if config.OpenWorkspace {
		ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
	} else {
		ctx = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	}
	write(token, r.WithContext(ctx))
}

// Recheck write permission and scope after any pre-transaction lookup.
func recheckClientTemplateWriter(w http.ResponseWriter, r *http.Request, original storage.ServiceToken) bool {
	if templateReadStopped(w, r) {
		return false
	}
	current, err := serviceauth.Header(r, tokenHeader)
	if templateReadStopped(w, r) {
		return false
	}
	if err != nil || current.ID != original.ID || current.EnvironmentID != original.EnvironmentID {
		status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
		reject(w, status, 10, "Invalid service credential or environment")
		return false
	}
	return true
}

func readClientTemplateJSON(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		reject(w, http.StatusUnsupportedMediaType, 403, "Content-Type must be application/json")
		return nil, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxClientTemplateValidationBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(w, http.StatusRequestEntityTooLarge, 300, "Request body too large")
		} else if !templateReadStopped(w, r) {
			reject(w, http.StatusBadRequest, 402, "Unable to read request")
		}
		return nil, false
	}
	if qa.ValidateStrictJSON(r.Context(), data, maxClientTemplateValidationBytes) != nil || !uniqueJSONFields(data) {
		if !templateReadStopped(w, r) {
			reject(w, http.StatusUnprocessableEntity, 402, "Invalid JSON")
		}
		return nil, false
	}
	return data, true
}

func validClientTemplateAlias(alias string) bool {
	return alias == "" || storage.ValidEmailTemplateReference(alias) && (alias[0] < '0' || alias[0] > '9')
}

func rejectClientTemplateWrite(w http.ResponseWriter, r *http.Request, err error, action string) {
	if templateReadStopped(w, r) {
		return
	}
	switch {
	case errors.Is(err, storage.ErrInvalidEmailTemplate):
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid template content")
	case errors.Is(err, storage.ErrEmailTemplateReference):
		reject(w, http.StatusUnprocessableEntity, 1122, "Template alias already used")
	case errors.Is(err, storage.ErrEmailTemplateLimit):
		reject(w, http.StatusUnprocessableEntity, 1105, "Template limit reached")
	case errors.Is(err, storage.ErrEmailTemplateLayout):
		reject(w, http.StatusUnprocessableEntity, 1101, "Layout template unavailable")
	case errors.Is(err, storage.ErrEmailTemplateNotFound):
		reject(w, http.StatusNotFound, 1101, "Template not found")
	case errors.Is(err, storage.ErrEmailTemplateChanged):
		reject(w, http.StatusConflict, 1101, "Template changed; retry")
	case errors.Is(err, storage.ErrEmailLayoutInUse):
		reject(w, http.StatusUnprocessableEntity, 1130, "Layout template is in use")
	case errors.Is(err, storage.ErrEnvironmentNotFound):
		status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
		reject(w, status, 10, "Invalid service credential or environment")
	default:
		reject(w, http.StatusInternalServerError, 101, "Unable to "+action+" template")
	}
}
