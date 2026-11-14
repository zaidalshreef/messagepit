package apiv1

import (
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/gorilla/mux"
)

// RedactEnvironmentSMS clears the body of a capture in an authorized environment.
func RedactEnvironmentSMS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	vars := mux.Vars(r)
	r = mux.SetURLVars(r, map[string]string{"env": environment.ID, "kind": "sms", "record": vars["record"]})
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	message, err := storage.GetSMSContext(r.Context(), id)
	if !recheckScopedRecord(w, r) {
		return
	}
	if err != nil {
		groupError(w, err)
		return
	}
	if err := storage.RedactSMS(r.Context(), environment.ID, id, twilio.CapturedSMSSegmentCount(message)); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RedactStandaloneSMS is available only to the standalone mailbox.
func RedactStandaloneSMS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	id := mux.Vars(r)["id"]
	if id == "" || id == "latest" {
		http.NotFound(w, r)
		return
	}
	message, err := storage.GetSMSContext(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := storage.RedactSMS(r.Context(), "", id, twilio.CapturedSMSSegmentCount(message)); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
