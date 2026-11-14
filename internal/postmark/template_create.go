package postmark

import (
	"bytes"
	"context"
	"encoding/json"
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

type clientTemplateCreateRequest struct {
	Name, Alias, Subject, TextBody, HtmlBody, TemplateType, LayoutTemplate string
}

// CreateClientTemplate creates a standard template in the selected local environment.
func CreateClientTemplate(w http.ResponseWriter, r *http.Request) {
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
		reject(w, http.StatusServiceUnavailable, 101, "Template creation is busy; retry")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		reject(w, http.StatusUnsupportedMediaType, 403, "Content-Type must be application/json")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxClientTemplateValidationBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(w, http.StatusRequestEntityTooLarge, 300, "Request body too large")
		} else if !templateReadStopped(w, r) {
			reject(w, http.StatusBadRequest, 402, "Unable to read request")
		}
		return
	}
	if qa.ValidateStrictJSON(ctx, data, maxClientTemplateValidationBytes) != nil || !uniqueJSONFields(data) {
		if !templateReadStopped(w, r) {
			reject(w, http.StatusUnprocessableEntity, 402, "Invalid JSON")
		}
		return
	}
	var input *clientTemplateCreateRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input == nil {
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported template fields")
		return
	}
	if input.TemplateType != "" && input.TemplateType != "Standard" && input.TemplateType != "Layout" || input.TemplateType == "Layout" && input.LayoutTemplate != "" {
		reject(w, http.StatusUnprocessableEntity, 1122, "Invalid template type or layout")
		return
	}
	if input.Alias != "" && (!storage.ValidEmailTemplateReference(input.Alias) || input.Alias[0] >= '0' && input.Alias[0] <= '9') {
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid template alias")
		return
	}
	if input.LayoutTemplate != "" && (!storage.ValidEmailTemplateReference(input.LayoutTemplate) || input.LayoutTemplate[0] >= '0' && input.LayoutTemplate[0] <= '9') {
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid layout alias")
		return
	}
	if config.OpenWorkspace {
		ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
	} else {
		ctx = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	}
	template, identity, err := storage.CreateEmailClientTemplate(ctx, token.EnvironmentID, storage.EmailTemplate{
		Name: input.Name, Reference: input.Alias, Kind: input.TemplateType, LayoutReference: input.LayoutTemplate, Subject: input.Subject, Text: input.TextBody, HTML: input.HtmlBody,
	})
	if err != nil {
		if templateReadStopped(w, r) {
			return
		}
		switch {
		case errors.Is(err, storage.ErrInvalidEmailTemplate):
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid template content")
		case errors.Is(err, storage.ErrEmailTemplateReference):
			reject(w, http.StatusUnprocessableEntity, 1105, "Template alias already used")
		case errors.Is(err, storage.ErrEmailTemplateLimit):
			reject(w, http.StatusUnprocessableEntity, 300, "Template limit reached")
		case errors.Is(err, storage.ErrEmailTemplateLayout):
			reject(w, http.StatusUnprocessableEntity, 1122, "Layout template unavailable")
		case errors.Is(err, storage.ErrEnvironmentNotFound):
			status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
			reject(w, status, 10, "Invalid service credential or environment")
		default:
			reject(w, http.StatusInternalServerError, 101, "Unable to create template")
		}
		return
	}
	respond(w, http.StatusOK, templateSummary(storage.EmailClientTemplateSummary{
		ID: template.ID, Name: template.Name, Reference: template.Reference, Revision: template.Revision, ClientID: identity.ClientID, Kind: template.Kind, LayoutID: template.LayoutID, LayoutReference: input.LayoutTemplate,
	}))
}
