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

// EnvironmentWebhookHMACAssertion checks one captured signature using a transient key.
func EnvironmentWebhookHMACAssertion(w http.ResponseWriter, r *http.Request) {
	environmentWebhookHMACAssertion(w, r, qa.CheckWebhookHMAC)
}

func environmentWebhookHMACAssertion(w http.ResponseWriter, r *http.Request, check func(context.Context, []byte, []byte, qa.WebhookHMACAssertion) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel, id, ok := webhookAssertionContext(w, r)
	if !ok {
		return
	}
	defer cancel()
	request, err := io.ReadAll(io.LimitReader(r.Body, qa.MaxWebhookHMACRequestBytes+1))
	if err != nil {
		http.Error(w, "Invalid signature check", http.StatusBadRequest)
		return
	}
	assertion, err := qa.ParseWebhookHMACRequest(ctx, request)
	if err != nil {
		if ctx.Err() != nil {
			http.NotFound(w, r)
		} else {
			http.Error(w, "Invalid signature check", http.StatusBadRequest)
		}
		return
	}
	if storage.IsWebhookCredentialHeader(assertion.Header) {
		http.Error(w, "This header is not available for checks", http.StatusBadRequest)
		return
	}
	if !acquireWebhookAssertion(w, r, "Webhook check is busy; retry the request") {
		return
	}
	defer func() { <-webhookAssertionSlots }()
	// One bounded database read keeps the signature and exact body in one snapshot.
	capture, readErr := storage.ReadWebhookReplayContext(ctx, id)
	result := ""
	if readErr == nil {
		result, err = check(ctx, capture.Body, []byte(capture.Headers), assertion)
	}
	if ctx.Err() != nil {
		http.NotFound(w, r)
		return
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if readErr != nil {
		switch {
		case errors.Is(readErr, storage.ErrWebhookReplayTooLarge), errors.Is(readErr, storage.ErrUnreadableCapture):
			http.Error(w, "Captured request is not supported for this check", http.StatusUnprocessableEntity)
		case errors.Is(readErr, sql.ErrNoRows):
			http.NotFound(w, r)
		default:
			http.Error(w, "Unable to check the captured signature", http.StatusInternalServerError)
		}
		return
	}
	switch {
	case errors.Is(err, qa.ErrInvalidHeaderRequest):
		http.Error(w, "Invalid signature check", http.StatusBadRequest)
		return
	case errors.Is(err, qa.ErrInvalidHeaderDocument):
		http.Error(w, "Captured headers are not supported for this check", http.StatusUnprocessableEntity)
		return
	case err != nil:
		http.Error(w, "Unable to check the captured signature", http.StatusInternalServerError)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Matched bool   `json:"matched"`
		Reason  string `json:"reason"`
	}{Matched: result == "match", Reason: result})
}
