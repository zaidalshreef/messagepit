package apiv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
)

// EnvironmentSimulatedSMSStatus queues a selected status for a captured SMS.
func EnvironmentSimulatedSMSStatus(w http.ResponseWriter, r *http.Request) {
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
	var input twilio.SimulatedSMSStatus
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	err = twilio.SimulateSMSStatus(r.Context(), environment.ID, id, input)
	switch {
	case errors.Is(err, twilio.ErrInvalidSMSStatus):
		http.Error(w, "Invalid SMS status simulation", http.StatusBadRequest)
	case errors.Is(err, twilio.ErrSMSStatusDenied):
		http.Error(w, "Destination is not approved", http.StatusForbidden)
	case errors.Is(err, storage.ErrSMSCallbackInProgress):
		http.Error(w, "A callback is already in progress", http.StatusConflict)
	case errors.Is(err, twilio.ErrSMSStatusUnavailable):
		http.Error(w, "SMS status simulation is unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, storage.ErrSMSStatusRequiresSQLite):
		http.Error(w, "SMS status simulation requires a SQLite workspace", http.StatusServiceUnavailable)
	case err != nil:
		groupError(w, err)
	default:
		groupJSON(w, http.StatusAccepted, struct {
			ID string `json:"id"`
		}{ID: id})
	}
}
