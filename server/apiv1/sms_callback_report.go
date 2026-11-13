package apiv1

import (
	"net/http"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// EnvironmentSMSCallbackReport returns content-free outcomes for an authorized SMS.
func EnvironmentSMSCallbackReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	report, err := storage.ReadSMSCallbackReport(r.Context(), mux.Vars(r)["env"], id)
	if err != nil {
		groupError(w, err)
		return
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if report == nil {
		report = &storage.SMSCallbackReport{State: "not_recorded", Attempts: []storage.SMSCallbackAttempt{}}
	}
	groupJSON(w, http.StatusOK, report)
}
