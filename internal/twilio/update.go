package twilio

import (
	"database/sql"
	"errors"
	"mime"
	"net/http"

	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// UpdateMessage clears a captured body or cancels a pending scheduled SMS.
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
	if err := r.ParseForm(); err != nil || len(r.PostForm) != 1 {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid update parameters")
		return
	}
	notFound := func() { twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found") }
	if status, present := r.PostForm["Status"]; present {
		if len(status) != 1 || status[0] != "canceled" {
			twilioError(w, http.StatusBadRequest, 30400, "Invalid update parameters")
			return
		}
		err := storage.CancelScheduledTwilioSMS(r.Context(), token, account, id)
		switch {
		case errors.Is(err, storage.ErrRecordNotFound):
			notFound()
			return
		case errors.Is(err, storage.ErrScheduledSMSNotPending):
			twilioError(w, http.StatusBadRequest, 30409, "This message cannot be canceled")
			return
		case err != nil:
			if r.Context().Err() == nil {
				httpError(w, http.StatusInternalServerError, "unable to cancel message")
			}
			return
		}
		FetchMessage(w, r)
		return
	}
	if len(r.PostForm["Body"]) != 1 || r.PostForm["Body"][0] != "" {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid update parameters")
		return
	}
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
	if err := storage.RedactTwilioSMS(r.Context(), token, account, id, CapturedSMSSegmentCount(message)); errors.Is(err, storage.ErrRecordNotFound) {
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
