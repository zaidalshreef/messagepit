package apiv1

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// Bound JSON checks that may each read and parse a captured webhook body.
var webhookJSONAssertionSlots = make(chan struct{}, 4)

// EnvironmentWebhookJSONAssertion compares a JSON value in one authorized capture.
func EnvironmentWebhookJSONAssertion(w http.ResponseWriter, r *http.Request) {
	environmentWebhookJSONAssertion(w, r, qa.CheckJSON)
}

func environmentWebhookJSONAssertion(w http.ResponseWriter, r *http.Request, check func(context.Context, []byte, string, []byte) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		if lifetime.Err() != nil {
			http.NotFound(w, r)
			return
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	request, err := io.ReadAll(io.LimitReader(r.Body, qa.MaxJSONAssertionRequestBytes+1))
	if err != nil {
		http.Error(w, "Invalid assertion request", http.StatusBadRequest)
		return
	}
	pointer, expected, err := qa.ParseJSONAssertionRequest(ctx, request)
	if err != nil {
		if ctx.Err() != nil {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Invalid assertion request", http.StatusBadRequest)
		return
	}
	select {
	case webhookJSONAssertionSlots <- struct{}{}:
		defer func() { <-webhookJSONAssertionSlots }()
	default:
		if !recheckScopedRecord(w, r) {
			return
		}
		w.Header().Set("Retry-After", "1")
		http.Error(w, "JSON check is busy; retry the request", http.StatusServiceUnavailable)
		return
	}
	message, readErr := storage.GetWebhookContext(ctx, id)
	result := ""
	if readErr == nil {
		if message.BodySize != int64(len(message.Body)) {
			err = qa.ErrInvalidJSONDocument
		} else {
			result, err = check(ctx, []byte(message.Body), pointer, expected)
		}
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if readErr != nil {
		if errors.Is(readErr, storage.ErrUnreadableCapture) {
			groupError(w, readErr)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	switch {
	case errors.Is(err, qa.ErrInvalidJSONPointer), errors.Is(err, qa.ErrInvalidJSONExpected):
		http.Error(w, "Invalid JSON pointer or expected value", http.StatusBadRequest)
		return
	case errors.Is(err, qa.ErrInvalidJSONDocument):
		http.Error(w, "Captured body is not supported JSON", http.StatusUnprocessableEntity)
		return
	case err != nil:
		http.Error(w, "Unable to check the captured body", http.StatusInternalServerError)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Matched bool   `json:"matched"`
		Reason  string `json:"reason"`
	}{Matched: result == "match", Reason: result})
}
