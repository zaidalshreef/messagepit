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

// Bound webhook checks that read and parse captured body or header data.
var webhookAssertionSlots = make(chan struct{}, 4)

func webhookAssertionContext(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc, string, bool) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return nil, nil, "", false
	}
	ctx := r.Context()
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		if lifetime.Err() != nil {
			http.NotFound(w, r)
			return nil, nil, "", false
		}
		ctx, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		return ctx, func() { stop(); cancel() }, id, true
	}
	return ctx, func() {}, id, true
}

func acquireWebhookAssertion(w http.ResponseWriter, r *http.Request, message string) bool {
	select {
	case webhookAssertionSlots <- struct{}{}:
		return true
	default:
		if !recheckScopedRecord(w, r) {
			return false
		}
		w.Header().Set("Retry-After", "1")
		http.Error(w, message, http.StatusServiceUnavailable)
		return false
	}
}

// EnvironmentWebhookJSONAssertion compares a JSON value in one authorized capture.
func EnvironmentWebhookJSONAssertion(w http.ResponseWriter, r *http.Request) {
	environmentWebhookJSONAssertion(w, r, qa.CheckJSON)
}

func environmentWebhookJSONAssertion(w http.ResponseWriter, r *http.Request, check func(context.Context, []byte, string, []byte) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel, id, ok := webhookAssertionContext(w, r)
	if !ok {
		return
	}
	defer cancel()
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
	if !acquireWebhookAssertion(w, r, "JSON check is busy; retry the request") {
		return
	}
	defer func() { <-webhookAssertionSlots }()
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
