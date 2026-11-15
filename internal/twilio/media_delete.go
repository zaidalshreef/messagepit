package twilio

import (
	"errors"
	"net/http"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// DeleteMedia removes a local reference, not the external file it points to.
func DeleteMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	vars := mux.Vars(r)
	account, sid := vars["AccountSid"], vars["MediaSid"]
	token, ok := messageWriter(w, r, account)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		httpError(w, http.StatusBadRequest, "invalid media parameters")
		return
	}
	for attempt := 0; attempt < 3; attempt++ {
		message, ok := readMediaCapture(w, r)
		if !ok {
			return
		}
		index := mediaIndex(message, sid)
		if index < 0 {
			twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
			return
		}
		err := storage.DeleteTwilioSMSMedia(r.Context(), token, account, message, message.MediaOrdinals[index], CapturedSMSSegmentCount(message))
		switch {
		case err == nil:
			w.Header().Set("X-MIM-DevLab-Simulation", "true")
			w.WriteHeader(http.StatusNoContent)
			return
		case errors.Is(err, storage.ErrRecordNotFound):
			twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
			return
		case errors.Is(err, storage.ErrSMSMediaConflict):
			continue
		default:
			if r.Context().Err() == nil {
				httpError(w, http.StatusInternalServerError, "unable to delete media")
			}
			return
		}
	}
	if r.Context().Err() == nil {
		httpError(w, http.StatusConflict, "media changed or its incoming callback is still pending")
	}
}
