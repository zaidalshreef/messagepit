package twilio

import (
	"database/sql"
	"errors"
	"mime"
	"net/http"
	"strconv"

	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// UpdateMessage clears a captured SMS body without deleting the capture.
func UpdateMessage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	account, id := mux.Vars(r)["AccountSid"], mux.Vars(r)["MessageSid"]
	token, ok := messageWriter(w, r, account)
	if !ok {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid update parameters")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm) != 1 || len(r.PostForm["Body"]) != 1 || r.PostForm["Body"][0] != "" {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid update parameters")
		return
	}
	notFound := func() { twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found") }
	if token.EnvironmentID != "" {
		owned, err := storage.RecordInEnvironment(r.Context(), "sms", id, token.EnvironmentID)
		if err != nil {
			httpError(w, http.StatusInternalServerError, "unable to update message")
			return
		}
		if !owned {
			notFound()
			return
		}
	}
	message, err := storage.GetSMSContext(r.Context(), id)
	if token.EnvironmentID != "" {
		current, authErr := serviceauth.Basic(r, account)
		if authErr != nil || current.ID != token.ID || current.EnvironmentID != token.EnvironmentID {
			notFound()
			return
		}
		owned, ownershipErr := storage.RecordInEnvironment(r.Context(), "sms", id, token.EnvironmentID)
		if ownershipErr != nil {
			httpError(w, http.StatusInternalServerError, "unable to update message")
			return
		}
		if !owned {
			notFound()
			return
		}
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && message.AccountSID != account {
		notFound()
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "unable to update message")
		return
	}
	segments := message.OriginalSegments
	if segments == 0 {
		segments, _ = strconv.Atoi(smsResponseSegments(message.Body, len(message.MediaURLs)))
	}
	if err := storage.RedactTwilioSMS(r.Context(), token, account, id, segments); errors.Is(err, storage.ErrRecordNotFound) {
		notFound()
		return
	} else if err != nil {
		if r.Context().Err() == nil {
			httpError(w, http.StatusInternalServerError, "unable to update message")
		}
		return
	}
	FetchMessage(w, r)
}
