package apiv1

import (
	"errors"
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
	report, history, err := storage.ReadSMSCallbackActivity(r.Context(), mux.Vars(r)["env"], id)
	if errors.Is(err, storage.ErrSMSStatusRequiresSQLite) {
		http.Error(w, "SMS callback activity requires a SQLite workspace", http.StatusServiceUnavailable)
		return
	}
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
	groupJSON(w, http.StatusOK, struct {
		*storage.SMSCallbackReport
		Previous []storage.SMSCallbackReport `json:"previous"`
	}{report, history})
}
