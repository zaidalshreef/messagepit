package apiv1

import (
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

// EnvironmentEmailSuppressions manages locally simulated inactive recipients.
func EnvironmentEmailSuppressions(w http.ResponseWriter, r *http.Request) {
	permission := access.ReadMessages
	if r.Method != http.MethodGet {
		permission = access.WriteMessages
	}
	environment, ok := environmentForRequest(w, r, permission)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(values) > 1 || len(values) == 1 && (len(values["stream"]) != 1 || !storage.ValidEmailStreamID(values["stream"][0])) {
		http.Error(w, "Invalid stream", http.StatusBadRequest)
		return
	}
	stream := storage.DefaultEmailStream
	if len(values["stream"]) == 1 {
		stream = values["stream"][0]
	}
	if r.Method == http.MethodGet {
		items, err := storage.ListEmailStreamSuppressions(r.Context(), environment.ID, stream)
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Suppressions []storage.EmailSuppression `json:"suppressions"`
		}{items})
		return
	}

	fields, ok := readTemplateObject(w, r, "email")
	if !ok {
		return
	}
	var email string
	if len(fields["email"]) == 0 || json.Unmarshal(fields["email"], &email) != nil {
		http.Error(w, "Invalid email address", http.StatusBadRequest)
		return
	}
	results, err := storage.ChangeEmailStreamSuppressions(r.Context(), environment.ID, stream, []string{email}, r.Method == http.MethodDelete)
	if err != nil {
		groupError(w, err)
		return
	}
	if len(results) != 1 || !results[0].Valid {
		http.Error(w, "Invalid email address", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
