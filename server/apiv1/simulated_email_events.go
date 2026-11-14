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
	"github.com/coreydaley/messagepit/internal/emailcallback"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

// EnvironmentSimulatedEmailEvents queues a selected local delivery scenario.
func EnvironmentSimulatedEmailEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	const limit = 4096
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	var input struct {
		Recipient   string `json:"recipient"`
		CallbackURL string `json:"callback_url"`
		Scenario    string `json:"scenario"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	jobID, err := emailcallback.SimulateEmailEvents(ctx, environment.ID, id, input.CallbackURL, input.Recipient, input.Scenario)
	switch {
	case errors.Is(err, emailcallback.ErrEventSimulationInvalid):
		http.Error(w, "Invalid event simulation", http.StatusBadRequest)
	case errors.Is(err, inboundemail.ErrInvalid):
		http.Error(w, "Captured email headers cannot be used", http.StatusUnprocessableEntity)
	case errors.Is(err, inboundemail.ErrTooLarge), errors.Is(err, storage.ErrEmailCallbackTooLarge):
		http.Error(w, "Email event exceeds the size limit", http.StatusRequestEntityTooLarge)
	case errors.Is(err, emailcallback.ErrEventSimulationDenied):
		http.Error(w, "Destination is not approved", http.StatusForbidden)
	case errors.Is(err, emailcallback.ErrEventSimulationUnavailable), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "Email event simulation is unavailable", http.StatusServiceUnavailable)
	case err != nil:
		groupError(w, err)
	default:
		groupJSON(w, http.StatusAccepted, struct {
			ID string `json:"id"`
		}{ID: jobID})
	}
}
