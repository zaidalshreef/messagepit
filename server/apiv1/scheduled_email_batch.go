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
	"github.com/gorilla/mux"
)

// UpdateEnvironmentScheduledEmailBatch changes one batch with write access.
func UpdateEnvironmentScheduledEmailBatch(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	updateScheduledEmailBatch(w, r, environment.ID)
}

// UpdateStandaloneScheduledEmailBatch changes only the standalone queue.
func UpdateStandaloneScheduledEmailBatch(w http.ResponseWriter, r *http.Request) {
	if config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	updateScheduledEmailBatch(w, r, "")
}

func updateScheduledEmailBatch(w http.ResponseWriter, r *http.Request, environmentID string) {
	w.Header().Set("Cache-Control", "no-store")
	expected, status, valid := scheduledEmailBatchTransition(w, r)
	if !valid {
		// The request body can arrive after a session or grant was revoked.
		if environmentID != "" {
			if !currentEnvironmentIdentity(r.Context(), environmentID, access.WriteMessages) {
				http.NotFound(w, r)
				return
			}
			if _, ok := environmentForRequest(w, r, access.WriteMessages); !ok {
				return
			}
		}
		http.Error(w, "Invalid batch status", http.StatusBadRequest)
		return
	}
	tokenID := ""
	if service, ok := websession.CurrentServicePrincipal(r.Context()); ok {
		tokenID = service.ID
	}
	err := storage.CompareAndSetScheduledEmailBatchControl(r.Context(), environmentID, tokenID, mux.Vars(r)["batch"], expected, status)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, storage.ErrScheduledEmailBatchNotFound), errors.Is(err, storage.ErrEnvironmentNotFound), errors.Is(err, storage.ErrInvalidToken):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrScheduledEmailBatchConflict), errors.Is(err, storage.ErrScheduledEmailBatchExpired), errors.Is(err, storage.ErrScheduledEmailBatchTooLate):
		http.Error(w, "Batch is no longer in the expected state", http.StatusConflict)
	case errors.Is(err, storage.ErrScheduledEmailBatchLimit):
		http.Error(w, "Scheduled batch limit reached", http.StatusTooManyRequests)
	default:
		groupError(w, err)
	}
}

func scheduledEmailBatchTransition(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	const limit = 4096
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil {
		return "", "", false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || len(fields) != 2 {
		return "", "", false
	}
	var expected, status string
	for name, value := range map[string]*string{"expected_status": &expected, "status": &status} {
		raw, ok := fields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, value) != nil {
			return "", "", false
		}
	}
	validStatus := func(value string) bool { return value == "" || value == "pause" || value == "cancel" }
	return expected, status, validStatus(expected) && validStatus(status) && expected != status
}
