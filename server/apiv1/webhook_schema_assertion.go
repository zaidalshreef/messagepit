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

// EnvironmentWebhookSchemaAssertion checks an authorized captured body against
// a supported local JSON Schema without returning the body or schema.
func EnvironmentWebhookSchemaAssertion(w http.ResponseWriter, r *http.Request) {
	environmentWebhookSchemaAssertion(w, r, qa.CheckJSONSchema)
}

func environmentWebhookSchemaAssertion(w http.ResponseWriter, r *http.Request, check func(context.Context, []byte, []byte) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel, id, ok := webhookAssertionContext(w, r)
	if !ok {
		return
	}
	defer cancel()
	request, err := io.ReadAll(io.LimitReader(r.Body, qa.MaxJSONSchemaAssertionRequestBytes+1))
	if err != nil {
		http.Error(w, "Invalid schema check", http.StatusBadRequest)
		return
	}
	schema, err := qa.ParseJSONSchemaAssertionRequest(ctx, request)
	if err != nil {
		if ctx.Err() != nil {
			http.NotFound(w, r)
		} else {
			http.Error(w, "Invalid schema check", http.StatusBadRequest)
		}
		return
	}
	if !acquireWebhookAssertion(w, r, "Webhook check is busy; retry the request") {
		return
	}
	defer func() { <-webhookAssertionSlots }()
	body, readErr := storage.ReadWebhookAssertionBodyContext(ctx, id, qa.MaxJSONSchemaDocumentBytes)
	result := ""
	if readErr == nil {
		result, err = check(ctx, body, schema)
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if readErr != nil {
		switch {
		case errors.Is(readErr, storage.ErrWebhookAssertionBody):
			http.Error(w, "Captured body is not supported JSON", http.StatusUnprocessableEntity)
		case errors.Is(readErr, sql.ErrNoRows), ctx.Err() != nil:
			http.NotFound(w, r)
		default:
			http.Error(w, "Unable to check captured body", http.StatusInternalServerError)
		}
		return
	}
	switch {
	case errors.Is(err, qa.ErrInvalidJSONSchema):
		http.Error(w, "Invalid or unsupported JSON schema", http.StatusBadRequest)
		return
	case errors.Is(err, qa.ErrInvalidJSONDocument):
		http.Error(w, "Captured body is not supported JSON", http.StatusUnprocessableEntity)
		return
	case err != nil:
		http.Error(w, "Unable to check captured body", http.StatusInternalServerError)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Matched bool   `json:"matched"`
		Reason  string `json:"reason"`
	}{Matched: result == "match", Reason: result})
}
