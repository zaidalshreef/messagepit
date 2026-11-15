package apiv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// SMSQueueSettings manages the simulated outgoing hold for one environment.
func SMSQueueSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	principal, ok := groupPrincipal(w, r, true)
	if !ok {
		return
	}
	environment, ok := environmentForRequest(w, r, access.ManageProject)
	if !ok {
		return
	}
	if config.OpenWorkspace && r.Method != http.MethodGet && r.Header.Get("Origin") != "" && !websession.RequestOriginMatches(r) {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	settings, previous, present, err := storage.LoadManagedSMSQueueSettings(r.Context(), environment.ID)
	if !currentEnvironmentIdentity(r.Context(), environment.ID, access.ManageProject) {
		http.NotFound(w, r)
		return
	}
	if _, ok := environmentForRequest(w, r, access.ManageProject); !ok {
		return
	}
	if err != nil {
		http.Error(w, "SMS queue settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	revision := managedSettingsRevision(previous, present)
	if r.Method == http.MethodGet {
		groupJSON(w, http.StatusOK, struct {
			Revision string `json:"revision"`
			storage.SMSQueueSettings
		}{revision, settings})
		return
	}
	const limit = 1024
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var shape map[string]json.RawMessage
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil || json.Unmarshal(data, &shape) != nil || len(shape) != 3 || len(shape["revision"]) == 0 || len(shape["hold_seconds"]) == 0 || len(shape["default_validity_seconds"]) == 0 {
		http.Error(w, "Invalid SMS queue settings", http.StatusBadRequest)
		return
	}
	var input struct {
		Revision               string `json:"revision"`
		HoldSeconds            *int   `json:"hold_seconds"`
		DefaultValiditySeconds *int   `json:"default_validity_seconds"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Revision == "" || input.HoldSeconds == nil || input.DefaultValiditySeconds == nil || *input.HoldSeconds < 0 || *input.HoldSeconds > storage.MaxSMSQueueSeconds || *input.DefaultValiditySeconds < 0 || *input.DefaultValiditySeconds > storage.MaxSMSQueueSeconds {
		http.Error(w, "Invalid SMS queue settings", http.StatusBadRequest)
		return
	}
	if input.Revision != revision {
		http.Error(w, "SMS queue settings changed; reload and try again", http.StatusConflict)
		return
	}
	settings = storage.SMSQueueSettings{HoldSeconds: *input.HoldSeconds, DefaultValiditySeconds: *input.DefaultValiditySeconds}
	updated, err := storage.CompareAndSwapManagedSMSQueueSettings(r.Context(), principal, environment.ID, previous, present, settings)
	if errors.Is(err, storage.ErrManagedSettingsAccess) || errors.Is(err, storage.ErrEnvironmentNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "SMS queue settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if !updated {
		http.Error(w, "SMS queue settings changed; reload and try again", http.StatusConflict)
		return
	}
	encoded, _ := json.Marshal(settings)
	groupJSON(w, http.StatusOK, struct {
		Revision string `json:"revision"`
		storage.SMSQueueSettings
	}{managedSettingsRevision(string(encoded), true), settings})
}
