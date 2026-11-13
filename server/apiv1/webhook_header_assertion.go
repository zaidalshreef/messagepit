package apiv1

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

// EnvironmentWebhookHeaderAssertion checks one permitted captured header.
func EnvironmentWebhookHeaderAssertion(w http.ResponseWriter, r *http.Request) {
	environmentWebhookHeaderAssertion(w, r, qa.CheckHeader)
}

func environmentWebhookHeaderAssertion(w http.ResponseWriter, r *http.Request, check func(context.Context, []byte, qa.HeaderAssertion) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel, id, ok := webhookAssertionContext(w, r)
	if !ok {
		return
	}
	defer cancel()
	request, err := io.ReadAll(io.LimitReader(r.Body, qa.MaxHeaderAssertionRequestBytes+1))
	if err != nil {
		http.Error(w, "Invalid header check", http.StatusBadRequest)
		return
	}
	assertion, err := qa.ParseHeaderAssertionRequest(ctx, request)
	if err != nil {
		if ctx.Err() != nil {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Invalid header check", http.StatusBadRequest)
		return
	}
	if storage.IsWebhookCredentialHeader(assertion.Name) {
		http.Error(w, "This header is not available for checks", http.StatusBadRequest)
		return
	}
	if !acquireWebhookAssertion(w, r, "Webhook check is busy; retry the request") {
		return
	}
	defer func() { <-webhookAssertionSlots }()
	document, readErr := storage.ReadWebhookHeadersJSONContext(ctx, id, qa.MaxCapturedHeaderJSONBytes)
	result := ""
	if readErr == nil {
		result, err = check(ctx, document, assertion)
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if readErr != nil {
		switch {
		case errors.Is(readErr, storage.ErrWebhookHeadersTooLarge):
			http.Error(w, "Captured headers are not supported for this check", http.StatusUnprocessableEntity)
		case errors.Is(readErr, sql.ErrNoRows), ctx.Err() != nil:
			http.NotFound(w, r)
		default:
			http.Error(w, "Unable to check captured headers", http.StatusInternalServerError)
		}
		return
	}
	switch {
	case errors.Is(err, qa.ErrInvalidHeaderRequest):
		http.Error(w, "Invalid header check", http.StatusBadRequest)
		return
	case errors.Is(err, qa.ErrInvalidHeaderDocument):
		http.Error(w, "Captured headers are not supported for this check", http.StatusUnprocessableEntity)
		return
	case err != nil:
		http.Error(w, "Unable to check captured headers", http.StatusInternalServerError)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Matched bool   `json:"matched"`
		Reason  string `json:"reason"`
	}{Matched: result == "match", Reason: result})
}
