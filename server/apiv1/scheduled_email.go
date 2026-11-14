package apiv1

import (
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func scheduledEmailList(w http.ResponseWriter, r *http.Request, environmentID string) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := storage.ListScheduledEmails(r.Context(), environmentID)
	if environmentID != "" && !recheckEnvironmentRead(w, r, environmentID) {
		return
	}
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Scheduled []storage.ScheduledEmail `json:"scheduled"`
	}{items})
}

// EnvironmentScheduledEmails lists queued email in one authorized environment.
func EnvironmentScheduledEmails(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if ok {
		scheduledEmailList(w, r, environment.ID)
	}
}

// CancelEnvironmentScheduledEmail removes one queued email with write access.
func CancelEnvironmentScheduledEmail(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if err := storage.CancelScheduledEmail(r.Context(), environment.ID, mux.Vars(r)["scheduled"]); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// StandaloneScheduledEmails exposes only the standalone queue.
func StandaloneScheduledEmails(w http.ResponseWriter, r *http.Request) {
	if config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	scheduledEmailList(w, r, "")
}

// CancelStandaloneScheduledEmail removes a pending standalone email.
func CancelStandaloneScheduledEmail(w http.ResponseWriter, r *http.Request) {
	if config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if err := storage.CancelScheduledEmail(r.Context(), "", mux.Vars(r)["scheduled"]); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
