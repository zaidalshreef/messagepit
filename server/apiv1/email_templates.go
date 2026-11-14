package apiv1

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

const maxEmailTemplateRequest = 160 << 10

func templateObject(data []byte, allowed ...string) (map[string]json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return nil, false
	}
	permitted := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		permitted[name] = true
	}
	for name := range fields {
		if !permitted[name] || bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null")) {
			return nil, false
		}
	}
	return fields, true
}

func readTemplateObject(w http.ResponseWriter, r *http.Request, allowed ...string) (map[string]json.RawMessage, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEmailTemplateRequest))
	if err != nil {
		http.Error(w, "Invalid or oversized request", http.StatusBadRequest)
		return nil, false
	}
	if qa.ValidateStrictJSON(r.Context(), data, maxEmailTemplateRequest) != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return nil, false
	}
	fields, ok := templateObject(data, allowed...)
	if !ok {
		http.Error(w, "Invalid request", http.StatusBadRequest)
	}
	return fields, ok
}

func templateInput(fields map[string]json.RawMessage) (storage.EmailTemplate, bool) {
	if len(fields["name"]) == 0 {
		return storage.EmailTemplate{}, false
	}
	var input storage.EmailTemplate
	for name, value := range fields {
		var target *string
		switch name {
		case "name":
			target = &input.Name
		case "reference":
			target = &input.Reference
		case "kind":
			target = &input.Kind
		case "layout_id":
			target = &input.LayoutID
		case "subject":
			target = &input.Subject
		case "text":
			target = &input.Text
		case "html":
			target = &input.HTML
		default:
			return storage.EmailTemplate{}, false
		}
		if json.Unmarshal(value, target) != nil {
			return storage.EmailTemplate{}, false
		}
	}
	if len(fields["subject"]) == 0 && input.Kind != "Layout" {
		return storage.EmailTemplate{}, false
	}
	return input, true
}

// EnvironmentEmailTemplates lists or creates reusable templates.
func EnvironmentEmailTemplates(w http.ResponseWriter, r *http.Request) {
	permission := access.ReadMessages
	if r.Method == http.MethodPost {
		permission = access.WriteMessages
	}
	environment, ok := environmentForRequest(w, r, permission)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		items, err := storage.ListEmailTemplates(r.Context(), environment.ID)
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Templates []storage.EmailTemplate `json:"templates"`
		}{items})
		return
	}
	fields, ok := readTemplateObject(w, r, "name", "reference", "kind", "layout_id", "subject", "text", "html")
	if !ok {
		return
	}
	input, ok := templateInput(fields)
	if !ok {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	item, err := storage.CreateEmailTemplate(r.Context(), environment.ID, input)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, struct {
		Template storage.EmailTemplate `json:"template"`
	}{item})
}

// EnvironmentEmailTemplate reads, updates or deletes one scoped template.
func EnvironmentEmailTemplate(w http.ResponseWriter, r *http.Request) {
	permission := access.ReadMessages
	if r.Method != http.MethodGet {
		permission = access.WriteMessages
	}
	environment, ok := environmentForRequest(w, r, permission)
	if !ok {
		return
	}
	id := mux.Vars(r)["template"]
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		item, err := storage.GetEmailTemplate(r.Context(), environment.ID, id)
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Template storage.EmailTemplate `json:"template"`
		}{item})
	case http.MethodPut:
		fields, ok := readTemplateObject(w, r, "revision", "template")
		if !ok {
			return
		}
		var revision int64
		inputFields, inputOK := templateObject(fields["template"], "name", "reference", "kind", "layout_id", "subject", "text", "html")
		input, valid := templateInput(inputFields)
		if !inputOK || !valid || len(fields["revision"]) == 0 || json.Unmarshal(fields["revision"], &revision) != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		// Older clients do not send these fields; updates must preserve them.
		if _, reference := inputFields["reference"]; !reference || inputFields["kind"] == nil || inputFields["layout_id"] == nil {
			previous, err := storage.GetEmailTemplate(r.Context(), environment.ID, id)
			if err != nil {
				if recheckEnvironmentRead(w, r, environment.ID) {
					groupError(w, err)
				}
				return
			}
			if !reference {
				input.Reference = previous.Reference
			}
			if inputFields["kind"] == nil {
				input.Kind = previous.Kind
			}
			if inputFields["layout_id"] == nil {
				input.LayoutID = previous.LayoutID
			}
		}
		item, err := storage.UpdateEmailTemplate(r.Context(), environment.ID, id, revision, input)
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Template storage.EmailTemplate `json:"template"`
		}{item})
	case http.MethodDelete:
		if err := storage.DeleteEmailTemplate(r.Context(), environment.ID, id); err != nil {
			groupError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// EnvironmentEmailTemplateRevisions lists metadata or reads one historical version.
func EnvironmentEmailTemplateRevisions(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	vars := mux.Vars(r)
	if value := vars["revision"]; value != "" {
		revision, err := strconv.ParseInt(value, 10, 64)
		if err != nil || revision < 1 || strconv.FormatInt(revision, 10) != value {
			http.NotFound(w, r)
			return
		}
		item, err := storage.GetEmailTemplateRevision(r.Context(), environment.ID, vars["template"], revision)
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Template storage.EmailTemplate `json:"template"`
		}{item})
		return
	}
	items, err := storage.ListEmailTemplateRevisions(r.Context(), environment.ID, vars["template"])
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Revisions []storage.EmailTemplateRevision `json:"revisions"`
	}{items})
}

// EnvironmentEmailTemplatePreview renders without storing or contacting any service.
func EnvironmentEmailTemplatePreview(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	fields, ok := readTemplateObject(w, r, "data", "revision")
	if !ok {
		return
	}
	if len(fields["data"]) == 0 {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	var item storage.EmailTemplate
	var err error
	if len(fields["revision"]) != 0 {
		var revision int64
		if json.Unmarshal(fields["revision"], &revision) != nil || revision < 1 {
			http.Error(w, "Invalid revision", http.StatusBadRequest)
			return
		}
		item, err = storage.GetEmailTemplateRevision(r.Context(), environment.ID, mux.Vars(r)["template"], revision)
	} else {
		item, err = storage.GetEmailTemplate(r.Context(), environment.ID, mux.Vars(r)["template"])
	}
	if err != nil {
		if recheckEnvironmentRead(w, r, environment.ID) {
			groupError(w, err)
		}
		return
	}
	var rendered mailtemplate.Definition
	if item.Kind == "Layout" {
		rendered, err = mailtemplate.PreviewLayout(item.Definition(), fields["data"])
	} else {
		layout, layoutErr := storage.ResolveEmailTemplateLayout(r.Context(), environment.ID, item)
		if layoutErr != nil {
			err = layoutErr
		} else {
			rendered, err = mailtemplate.RenderWithLayout(item.Definition(), layout, fields["data"])
		}
	}
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	if err != nil {
		http.Error(w, "Invalid template or test data", http.StatusBadRequest)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Rendered mailtemplate.Definition `json:"rendered"`
	}{rendered})
}

// EnvironmentEmailTemplateDraftPreview renders an unsaved draft in the same scope.
func EnvironmentEmailTemplateDraftPreview(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	fields, ok := readTemplateObject(w, r, "template", "data")
	if !ok {
		return
	}
	inputFields, inputOK := templateObject(fields["template"], "name", "reference", "kind", "layout_id", "subject", "text", "html")
	input, valid := templateInput(inputFields)
	if !inputOK || !valid || len(fields["data"]) == 0 {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	var rendered mailtemplate.Definition
	var err error
	if input.Kind == "Layout" {
		if input.LayoutID != "" {
			err = storage.ErrInvalidEmailTemplate
		} else {
			rendered, err = mailtemplate.PreviewLayout(input.Definition(), fields["data"])
		}
	} else if input.Kind != "" && input.Kind != "Standard" {
		err = storage.ErrInvalidEmailTemplate
	} else {
		var layout *mailtemplate.Definition
		if input.LayoutID != "" {
			value, loadErr := storage.GetEmailLayout(r.Context(), environment.ID, input.LayoutID)
			if loadErr != nil {
				err = loadErr
			} else {
				layout = &value
			}
		}
		if err == nil {
			rendered, err = mailtemplate.RenderWithLayout(input.Definition(), layout, fields["data"])
		}
	}
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	if err != nil {
		http.Error(w, "Invalid template or test data", http.StatusBadRequest)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Rendered mailtemplate.Definition `json:"rendered"`
	}{rendered})
}
