package twilio

import (
	"crypto/subtle"
	"errors"
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func messageWriter(w http.ResponseWriter, r *http.Request, account string) (storage.ServiceToken, bool) {
	var token storage.ServiceToken
	if config.WorkspaceEnabled() {
		var err error
		token, err = serviceauth.Basic(r, account)
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			httpError(w, status, message)
			return storage.ServiceToken{}, false
		}
	} else if config.TwilioAuthToken != "" {
		username, password, ok := r.BasicAuth()
		if !ok || username != account || subtle.ConstantTimeCompare([]byte(password), []byte(config.TwilioAuthToken)) != 1 {
			httpError(w, http.StatusForbidden, "invalid credentials")
			return storage.ServiceToken{}, false
		}
	}
	return token, true
}

// DeleteMessage removes one captured message through the local client API.
func DeleteMessage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	account, id := mux.Vars(r)["AccountSid"], mux.Vars(r)["MessageSid"]
	token, ok := messageWriter(w, r, account)
	if !ok {
		return
	}
	if err := storage.DeleteTwilioSMS(r.Context(), token, account, id); errors.Is(err, storage.ErrRecordNotFound) {
		twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
		return
	} else if err != nil {
		if r.Context().Err() == nil {
			httpError(w, http.StatusInternalServerError, "unable to delete message")
		}
		return
	}
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.WriteHeader(http.StatusNoContent)
}
