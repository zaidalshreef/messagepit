package apiv1

import (
	"net/http"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// EnvironmentEmailCallbackActivity returns content-free outcomes for an authorized email.
func EnvironmentEmailCallbackActivity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	activity, err := storage.ReadEmailCallbackActivity(r.Context(), mux.Vars(r)["env"], id)
	if err != nil {
		groupError(w, err)
		return
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	groupJSON(w, http.StatusOK, activity)
}
