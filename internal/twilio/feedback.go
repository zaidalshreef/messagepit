package twilio

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// CreateMessageFeedback records a locally reported recipient action.
func CreateMessageFeedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	account, id := mux.Vars(r)["AccountSid"], mux.Vars(r)["MessageSid"]
	token, ok := messageWriter(w, r, account)
	if !ok {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid feedback parameters")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm) != 1 || len(r.PostForm["Outcome"]) != 1 || r.PostForm["Outcome"][0] != "confirmed" {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid feedback parameters")
		return
	}
	confirmedAt, err := storage.ConfirmTwilioSMSFeedback(r.Context(), token, account, id)
	if errors.Is(err, storage.ErrRecordNotFound) {
		twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
		return
	}
	if err != nil {
		if r.Context().Err() == nil {
			httpError(w, http.StatusInternalServerError, "unable to report feedback")
		}
		return
	}
	date := time.UnixMilli(confirmedAt).UTC().Format(time.RFC1123Z)
	response := struct {
		AccountSID  string `json:"account_sid"`
		MessageSID  string `json:"message_sid"`
		Outcome     string `json:"outcome"`
		DateCreated string `json:"date_created"`
		DateUpdated string `json:"date_updated"`
		URI         string `json:"uri"`
	}{account, id, "confirmed", date, date, fmt.Sprintf("/%s/Accounts/%s/Messages/%s/Feedback.json", apiVersion, account, id)}
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(response)
}
