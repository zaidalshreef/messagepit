package apiv1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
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
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	const limit = 32 << 10
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil || !validEmailEventRequestFields(data) {
		if recheckEmailEventWriter(w, r, r.Context(), environment.ID) {
			http.Error(w, "Invalid request", http.StatusBadRequest)
		}
		return
	}
	var input struct {
		Recipient   string          `json:"recipient"`
		CallbackURL string          `json:"callback_url"`
		Scenario    string          `json:"scenario"`
		EventFormat json.RawMessage `json:"event_format"`
		LinkURL     json.RawMessage `json:"link_url"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil {
		if recheckEmailEventWriter(w, r, r.Context(), environment.ID) {
			http.Error(w, "Invalid request", http.StatusBadRequest)
		}
		return
	}
	format := ""
	if len(input.EventFormat) != 0 && (json.Unmarshal(input.EventFormat, &format) != nil || format == "") {
		if recheckEmailEventWriter(w, r, r.Context(), environment.ID) {
			http.Error(w, "Invalid request", http.StatusBadRequest)
		}
		return
	}
	linkURL := ""
	if len(input.LinkURL) != 0 && (bytes.Equal(bytes.TrimSpace(input.LinkURL), []byte("null")) || json.Unmarshal(input.LinkURL, &linkURL) != nil) {
		if recheckEmailEventWriter(w, r, r.Context(), environment.ID) {
			http.Error(w, "Invalid request", http.StatusBadRequest)
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	jobID, err := emailcallback.SimulateEmailEventsWithOptions(ctx, environment.ID, id, input.CallbackURL, input.Recipient, input.Scenario, format, linkURL)
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		http.Error(w, "Email event simulation is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		// A caller can lose access while a capture is being inspected. Avoid
		// revealing source-specific validation errors after that happens.
		if !recheckEmailEventWriter(w, r, ctx, environment.ID) {
			return
		}
	}
	switch {
	case errors.Is(err, emailcallback.ErrEventSimulationInvalid):
		http.Error(w, "Invalid event simulation", http.StatusBadRequest)
	case errors.Is(err, inboundemail.ErrInvalid):
		http.Error(w, "Captured email headers cannot be used", http.StatusUnprocessableEntity)
	case errors.Is(err, inboundemail.ErrTooLarge), errors.Is(err, storage.ErrEmailCallbackTooLarge):
		http.Error(w, "Email event exceeds the size limit", http.StatusRequestEntityTooLarge)
	case errors.Is(err, storage.ErrEmailEventSourceChanged):
		http.Error(w, "Captured email changed; refresh before trying again", http.StatusConflict)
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

func validEmailEventRequestFields(data []byte) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return false
	}
	seen := make(map[string]bool, len(fields))
	for name := range fields {
		canonical := ""
		for _, allowed := range []string{"recipient", "callback_url", "scenario", "event_format", "link_url"} {
			if strings.EqualFold(name, allowed) {
				canonical = allowed
				break
			}
		}
		if canonical == "" || seen[canonical] {
			return false
		}
		seen[canonical] = true
	}
	return true
}

func recheckEmailEventWriter(w http.ResponseWriter, r *http.Request, ctx context.Context, environmentID string) bool {
	if errors.Is(ctx.Err(), context.Canceled) {
		return false
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		http.Error(w, "Email event simulation is unavailable", http.StatusServiceUnavailable)
		return false
	}
	if !currentEnvironmentIdentity(ctx, environmentID, access.WriteMessages) {
		http.NotFound(w, r)
		return false
	}
	_, ok := environmentForRequest(w, r.WithContext(ctx), access.WriteMessages)
	return ok
}
