package apiv1

import (
	"errors"
	"net/http"

	"github.com/coreydaley/messagepit/internal/linkcheck"
	"github.com/coreydaley/messagepit/internal/storage"
)

// EnvironmentEmailLinks lists detected addresses without contacting them.
func EnvironmentEmailLinks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	message, err := storage.ReadMessageContext(r.Context(), id)
	if err != nil {
		if !recheckScopedRecord(w, r) {
			return
		}
		if errors.Is(err, storage.ErrUnreadableCapture) {
			groupError(w, err)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	addresses := linkcheck.ExtractWebAddresses(message)
	if !recheckScopedRecord(w, r) {
		return
	}
	groupJSON(w, http.StatusOK, addresses)
}
