package apiv1

import (
	"encoding/json"
	"net/http"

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
	if r.Method == http.MethodGet {
		items, err := storage.ListEmailSuppressions(r.Context(), environment.ID)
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
	results, err := storage.ChangeEmailSuppressions(r.Context(), environment.ID, []string{email}, r.Method == http.MethodDelete)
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
