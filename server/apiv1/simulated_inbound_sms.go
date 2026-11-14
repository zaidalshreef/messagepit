package apiv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/twilio"
)

// EnvironmentSimulatedInboundSMS queues one simulated incoming message.
func EnvironmentSimulatedInboundSMS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	const limit = 32 << 10
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	var input twilio.SimulatedInboundSMS
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	id, err := twilio.SimulateInboundSMS(r.Context(), environment.ID, input)
	switch {
	case errors.Is(err, twilio.ErrInvalidInboundSMS):
		http.Error(w, "Invalid incoming SMS", http.StatusBadRequest)
	case errors.Is(err, twilio.ErrInboundSMSDenied):
		http.Error(w, "Destination is not approved", http.StatusForbidden)
	case errors.Is(err, twilio.ErrInboundSMSUnavailable):
		http.Error(w, "Incoming SMS simulation is unavailable", http.StatusServiceUnavailable)
	case err != nil:
		groupError(w, err)
	default:
		groupJSON(w, http.StatusAccepted, struct {
			ID string `json:"id"`
		}{ID: id})
	}
}
