package apiv1

import (
	"encoding/json"
	"net/http"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func emailStreamField(fields map[string]json.RawMessage, name string, target any, required bool) bool {
	value, found := fields[name]
	if !found {
		return !required
	}
	return string(value) != "null" && json.Unmarshal(value, target) == nil
}

// EnvironmentEmailStreams lists or creates outgoing email streams.
func EnvironmentEmailStreams(w http.ResponseWriter, r *http.Request) {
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
		items, err := storage.ListEmailStreams(r.Context(), environment.ID)
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Streams []storage.EmailStream `json:"streams"`
		}{items})
		return
	}
	fields, ok := readTemplateObject(w, r, "id", "name", "description")
	if !ok {
		return
	}
	var stream storage.EmailStream
	if !emailStreamField(fields, "id", &stream.ID, true) ||
		!emailStreamField(fields, "name", &stream.Name, true) ||
		!emailStreamField(fields, "description", &stream.Description, false) {
		http.Error(w, "Invalid stream", http.StatusBadRequest)
		return
	}
	stream, err := storage.CreateEmailStream(r.Context(), environment.ID, stream)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, stream)
}

// UpdateEnvironmentEmailStream edits or archives a stream using its revision.
func UpdateEnvironmentEmailStream(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	fields, ok := readTemplateObject(w, r, "name", "description", "revision", "archived")
	if !ok {
		return
	}
	stream := storage.EmailStream{ID: mux.Vars(r)["stream"]}
	if !emailStreamField(fields, "name", &stream.Name, true) ||
		!emailStreamField(fields, "description", &stream.Description, true) ||
		!emailStreamField(fields, "revision", &stream.Revision, true) ||
		!emailStreamField(fields, "archived", &stream.Archived, true) {
		http.Error(w, "Invalid stream", http.StatusBadRequest)
		return
	}
	stream, err := storage.UpdateEmailStream(r.Context(), environment.ID, stream)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusOK, stream)
}
