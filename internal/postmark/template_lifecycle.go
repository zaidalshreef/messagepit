package postmark

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// Raw fields distinguish omitted properties from explicit null/empty values.
type clientTemplateUpdateRequest struct {
	Name, Alias, Subject, TextBody, HtmlBody, TemplateType, LayoutTemplate json.RawMessage
}

func optionalTemplateString(raw json.RawMessage) (string, bool, bool) {
	if len(raw) == 0 {
		return "", false, true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", true, true
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return "", true, false
	}
	return value, true, true
}

// UpdateClientTemplate applies an explicitly supplied local partial update.
func UpdateClientTemplate(w http.ResponseWriter, r *http.Request) {
	withClientTemplateWrite(w, r, "Template update is busy; retry", func(token storage.ServiceToken, r *http.Request) {
		data, ok := readClientTemplateJSON(w, r)
		if !ok {
			return
		}
		var patch *clientTemplateUpdateRequest
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&patch) != nil || patch == nil {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported template fields")
			return
		}
		// Type is immutable and alone does not make a meaningful update.
		if len(patch.Name)+len(patch.Alias)+len(patch.Subject)+len(patch.TextBody)+len(patch.HtmlBody)+len(patch.LayoutTemplate) == 0 {
			reject(w, http.StatusUnprocessableEntity, 300, "No template changes supplied")
			return
		}
		var values [7]string
		var present [7]bool
		for index, raw := range []json.RawMessage{patch.Name, patch.Alias, patch.Subject, patch.TextBody, patch.HtmlBody, patch.TemplateType, patch.LayoutTemplate} {
			var valid bool
			values[index], present[index], valid = optionalTemplateString(raw)
			if !valid {
				reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported template fields")
				return
			}
		}
		if present[1] && !validClientTemplateAlias(values[1]) || present[6] && !validClientTemplateAlias(values[6]) {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid template alias")
			return
		}
		if present[5] && values[5] != "" && values[5] != "Standard" && values[5] != "Layout" {
			reject(w, http.StatusUnprocessableEntity, 1122, "Invalid template type")
			return
		}
		identifier := mux.Vars(r)["template"]
		selected, identity, err := storage.GetEmailClientTemplate(r.Context(), token.EnvironmentID, identifier)
		if !recheckClientTemplateWriter(w, r, token) {
			return
		}
		if err != nil {
			rejectClientTemplateWrite(w, r, err, "update")
			return
		}
		if present[5] && values[5] != "" && values[5] != selected.Kind {
			reject(w, http.StatusUnprocessableEntity, 1122, "Template type cannot be changed")
			return
		}
		if selected.Kind == "Layout" && (present[2] || present[6]) {
			reject(w, http.StatusUnprocessableEntity, 1123, "A layout cannot specify a subject or another layout")
			return
		}
		input := selected
		input.LayoutReference = ""
		if present[0] {
			input.Name = values[0]
		}
		if present[1] {
			input.Reference = values[1]
		}
		if present[2] {
			input.Subject = values[2]
		}
		if present[3] {
			input.Text = values[3]
		}
		if present[4] {
			input.HTML = values[4]
		}
		if present[6] {
			input.LayoutID, input.LayoutReference = "", values[6]
		}
		updated, identity, err := storage.UpdateEmailClientTemplate(r.Context(), token.EnvironmentID, identifier, selected, identity, input)
		if err != nil {
			rejectClientTemplateWrite(w, r, err, "update")
			return
		}
		respond(w, http.StatusOK, templateSummary(storage.EmailClientTemplateSummary{
			ID: updated.ID, Name: updated.Name, Reference: updated.Reference, Revision: updated.Revision, ClientID: identity.ClientID,
			Kind: updated.Kind, LayoutID: updated.LayoutID, LayoutReference: updated.LayoutReference,
		}))
	})
}

// DeleteClientTemplate removes only the selected scoped revision and identity.
func DeleteClientTemplate(w http.ResponseWriter, r *http.Request) {
	withClientTemplateWrite(w, r, "Template deletion is busy; retry", func(token storage.ServiceToken, r *http.Request) {
		identifier := mux.Vars(r)["template"]
		selected, identity, err := storage.GetEmailClientTemplate(r.Context(), token.EnvironmentID, identifier)
		if !recheckClientTemplateWriter(w, r, token) {
			return
		}
		if err != nil {
			rejectClientTemplateWrite(w, r, err, "delete")
			return
		}
		if err := storage.DeleteEmailClientTemplate(r.Context(), token.EnvironmentID, identifier, selected, identity); err != nil {
			rejectClientTemplateWrite(w, r, err, "delete")
			return
		}
		respond(w, http.StatusOK, result{ErrorCode: 0, Message: fmt.Sprintf("Template %d removed.", identity.ClientID)})
	})
}
