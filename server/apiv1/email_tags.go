package apiv1

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// EnvironmentEmailTag adds or removes one literal tag from an owned email.
func EnvironmentEmailTag(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || !utf8.Valid(data) || !qa.ValidJSONSurrogates(data) {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, startErr := decoder.Token()
	key, keyErr := decoder.Token()
	value, valueErr := decoder.Token()
	end, endErr := decoder.Token()
	_, trailingErr := decoder.Token()
	tag, valid := value.(string)
	if startErr != nil || keyErr != nil || valueErr != nil || endErr != nil || trailingErr != io.EOF || start != json.Delim('{') || key != "tag" || end != json.Delim('}') || !valid || !storage.ValidEmailTag(tag) {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	tags, err := storage.ChangeEnvironmentEmailTag(r.Context(), environment.ID, mux.Vars(r)["record"], tag, r.Method == http.MethodPost)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Tags []string `json:"tags"`
	}{tags})
}

// EnvironmentTaggedEmails lists exact matches in one authorized environment.
func EnvironmentTaggedEmails(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	params := r.URL.Query()
	if len(params["tag"]) != 1 || !storage.ValidEmailTag(params.Get("tag")) || len(params["limit"]) > 1 || len(params["cursor"]) > 1 {
		http.Error(w, "Invalid tag or page", http.StatusBadRequest)
		return
	}
	limit := 50
	if params.Has("limit") {
		var err error
		limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
	}
	page, err := storage.ListEnvironmentTaggedEmails(r.Context(), environment.ID, params.Get("tag"), params.Get("cursor"), limit)
	if err != nil {
		groupError(w, err)
		return
	}
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	groupJSON(w, http.StatusOK, page)
}
