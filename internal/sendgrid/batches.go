package sendgrid

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

const maxBatchControlBody = 4096

type scheduledBatchResponse struct {
	BatchID string `json:"batch_id"`
	Status  string `json:"status,omitempty"`
}

// scheduledBatchScope applies the same access modes as email submission.
func scheduledBatchScope(w http.ResponseWriter, r *http.Request, readOnly bool) (string, string, bool) {
	var environmentID, tokenID string
	if config.WorkspaceEnabled() {
		var token storage.ServiceToken
		var err error
		if readOnly {
			token, err = serviceauth.BearerRead(r)
		} else {
			token, err = serviceauth.Bearer(r)
		}
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			jsonError(w, status, message)
			return "", "", false
		}
		environmentID = token.EnvironmentID
		if !config.OpenWorkspace {
			tokenID = token.ID
		}
	} else if !mailadapter.BearerAuth(w, r, config.SendGridAPIKey, "[sendgrid]") {
		return "", "", false
	}
	if len(r.Header.Values("On-Behalf-Of")) != 0 {
		jsonError(w, http.StatusBadRequest, "delegated accounts are not supported")
		return "", "", false
	}
	return environmentID, tokenID, true
}

func scheduledBatchError(w http.ResponseWriter, err error, notFoundStatus, limitStatus int) {
	switch {
	case errors.Is(err, storage.ErrInvalidToken), errors.Is(err, storage.ErrEnvironmentNotFound):
		status, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
		jsonError(w, status, message)
	case errors.Is(err, storage.ErrScheduledEmailBatchNotFound), errors.Is(err, storage.ErrScheduledEmailBatchExpired):
		jsonError(w, notFoundStatus, "batch_id is invalid or unavailable")
	case errors.Is(err, storage.ErrScheduledEmailBatchConflict), errors.Is(err, storage.ErrScheduledEmailBatchTooLate):
		jsonError(w, http.StatusBadRequest, "scheduled batch cannot be changed")
	case errors.Is(err, storage.ErrScheduledEmailBatchLimit):
		jsonError(w, limitStatus, "scheduled email batch limit reached")
	default:
		logger.Log().Error("[sendgrid] scheduled batch operation failed")
		jsonError(w, http.StatusInternalServerError, "unable to process scheduled batch")
	}
}

func writeScheduledBatchJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeScheduledBatchNoContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.WriteHeader(http.StatusNoContent)
}

func readScheduledBatchControl(w http.ResponseWriter, r *http.Request, withID bool) (string, string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBatchControlBody)
	data, err := io.ReadAll(r.Body)
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		jsonError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return "", "", false
	}
	if err != nil || !uniqueRequestObject(data) {
		jsonError(w, http.StatusBadRequest, "invalid scheduled batch request")
		return "", "", false
	}
	var raw map[string]json.RawMessage
	var input struct {
		BatchID string `json:"batch_id"`
		Status  string `json:"status"`
	}
	count := 1
	if withID {
		count = 2
	}
	if json.Unmarshal(data, &raw) != nil || json.Unmarshal(data, &input) != nil || len(raw) != count ||
		(input.Status != "pause" && input.Status != "cancel") || withID && (input.BatchID == "" || len(input.BatchID) > 128) {
		jsonError(w, http.StatusBadRequest, "invalid scheduled batch request")
		return "", "", false
	}
	return input.BatchID, input.Status, true
}

// CreateMailBatch issues an environment-scoped local batch ID.
func CreateMailBatch(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, false)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBatchControlBody)
	data, err := io.ReadAll(r.Body)
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		jsonError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if err != nil {
		jsonError(w, http.StatusBadRequest, "invalid scheduled batch request")
		return
	}
	if len(bytes.TrimSpace(data)) != 0 {
		var fields map[string]json.RawMessage
		if !uniqueRequestObject(data) || json.Unmarshal(data, &fields) != nil || len(fields) != 0 {
			jsonError(w, http.StatusBadRequest, "invalid scheduled batch request")
			return
		}
	}
	batch, err := storage.CreateScheduledEmailBatch(r.Context(), environmentID, tokenID)
	if err != nil {
		scheduledBatchError(w, err, http.StatusBadRequest, http.StatusTooManyRequests)
		return
	}
	writeScheduledBatchJSON(w, http.StatusCreated, scheduledBatchResponse{BatchID: batch.ID})
}

// GetMailBatch validates an issued local batch ID.
func GetMailBatch(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, true)
	if !ok {
		return
	}
	batch, err := storage.ReadScheduledEmailBatch(r.Context(), environmentID, tokenID, mux.Vars(r)["batch"])
	if err != nil {
		scheduledBatchError(w, err, http.StatusBadRequest, http.StatusTooManyRequests)
		return
	}
	if !time.Now().Before(batch.Expires) {
		jsonError(w, http.StatusBadRequest, "batch_id is invalid or unavailable")
		return
	}
	writeScheduledBatchJSON(w, http.StatusOK, scheduledBatchResponse{BatchID: batch.ID})
}

// ListScheduledSends returns only paused and canceled local batches.
func ListScheduledSends(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, true)
	if !ok {
		return
	}
	batches, err := storage.ListScheduledEmailBatchControls(r.Context(), environmentID, tokenID)
	if err != nil {
		scheduledBatchError(w, err, http.StatusNotFound, http.StatusBadRequest)
		return
	}
	result := make([]scheduledBatchResponse, 0, len(batches))
	for _, batch := range batches {
		result = append(result, scheduledBatchResponse{BatchID: batch.ID, Status: batch.Status})
	}
	writeScheduledBatchJSON(w, http.StatusOK, result)
}

// GetScheduledSend returns the control state of one local batch.
func GetScheduledSend(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, true)
	if !ok {
		return
	}
	batch, err := storage.ReadScheduledEmailBatch(r.Context(), environmentID, tokenID, mux.Vars(r)["batch"])
	if err != nil {
		scheduledBatchError(w, err, http.StatusNotFound, http.StatusBadRequest)
		return
	}
	if batch.Status == "" {
		jsonError(w, http.StatusNotFound, "scheduled batch control not found")
		return
	}
	writeScheduledBatchJSON(w, http.StatusOK, []scheduledBatchResponse{{BatchID: batch.ID, Status: batch.Status}})
}

// CreateScheduledSend pauses or cancels a local batch.
func CreateScheduledSend(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, false)
	if !ok {
		return
	}
	id, status, ok := readScheduledBatchControl(w, r, true)
	if !ok {
		return
	}
	if err := storage.CreateScheduledEmailBatchControl(r.Context(), environmentID, tokenID, id, status); err != nil {
		scheduledBatchError(w, err, http.StatusNotFound, http.StatusBadRequest)
		return
	}
	writeScheduledBatchJSON(w, http.StatusCreated, scheduledBatchResponse{BatchID: id, Status: status})
}

// UpdateScheduledSend changes an existing pause or cancellation.
func UpdateScheduledSend(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, false)
	if !ok {
		return
	}
	_, status, ok := readScheduledBatchControl(w, r, false)
	if !ok {
		return
	}
	id := mux.Vars(r)["batch"]
	if strings.TrimSpace(id) != id || id == "" || len(id) > 128 {
		jsonError(w, http.StatusNotFound, "scheduled batch control not found")
		return
	}
	if err := storage.UpdateScheduledEmailBatchControl(r.Context(), environmentID, tokenID, id, status); err != nil {
		scheduledBatchError(w, err, http.StatusNotFound, http.StatusBadRequest)
		return
	}
	writeScheduledBatchNoContent(w)
}

// DeleteScheduledSend removes an existing pause or cancellation.
func DeleteScheduledSend(w http.ResponseWriter, r *http.Request) {
	environmentID, tokenID, ok := scheduledBatchScope(w, r, false)
	if !ok {
		return
	}
	id := mux.Vars(r)["batch"]
	if strings.TrimSpace(id) != id || id == "" || len(id) > 128 {
		jsonError(w, http.StatusNotFound, "scheduled batch control not found")
		return
	}
	if err := storage.DeleteScheduledEmailBatchControl(r.Context(), environmentID, tokenID, id); err != nil {
		scheduledBatchError(w, err, http.StatusNotFound, http.StatusBadRequest)
		return
	}
	writeScheduledBatchNoContent(w)
}
