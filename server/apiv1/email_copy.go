package apiv1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

const maxEmailCopyRequestBytes = 1 << 20

// EnvironmentCopyEmail creates a local capture without sending the message.
func EnvironmentCopyEmail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEmailCopyRequestBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "Copy request is too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, maxEmailCopyRequestBytes) != nil {
		http.Error(w, "Invalid copy request", http.StatusBadRequest)
		return
	}
	var input struct {
		Recipients []string `json:"recipients"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil {
		http.Error(w, "Invalid copy request", http.StatusBadRequest)
		return
	}
	recipients, err := mailaddress.ParseRecipientFields(input.Recipients)
	if err != nil {
		http.Error(w, "Invalid recipients", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	copy, err := storage.RecaptureEmail(ctx, environment.ID, id, recipients, "", "")
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	switch {
	case errors.Is(err, storage.ErrInvalidEmailRecapture):
		http.Error(w, "Invalid copy request", http.StatusBadRequest)
	case errors.Is(err, storage.ErrEmailBatchTooLarge):
		http.Error(w, "Captured email is too large to copy", http.StatusRequestEntityTooLarge)
	case errors.Is(err, storage.ErrEmailRecaptureChanged):
		http.Error(w, "Captured email changed; refresh before trying again", http.StatusConflict)
	case errors.Is(err, storage.ErrEmailRecaptureUnavailable), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "Local copy is unavailable", http.StatusServiceUnavailable)
	case err != nil:
		groupError(w, err)
	default:
		groupJSON(w, http.StatusCreated, struct {
			ID string `json:"id"`
		}{ID: copy.ID})
	}
}
