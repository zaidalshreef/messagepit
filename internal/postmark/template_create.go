package postmark

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
)

type clientTemplateCreateRequest struct {
	Name, Alias, Subject, TextBody, HtmlBody, TemplateType, LayoutTemplate string
}

// CreateClientTemplate creates a template in the selected local environment.
func CreateClientTemplate(w http.ResponseWriter, r *http.Request) {
	withClientTemplateWrite(w, r, "Template creation is busy; retry", func(token storage.ServiceToken, r *http.Request) {
		data, ok := readClientTemplateJSON(w, r)
		if !ok {
			return
		}
		var input *clientTemplateCreateRequest
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input == nil {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported template fields")
			return
		}
		if input.TemplateType != "" && input.TemplateType != "Standard" && input.TemplateType != "Layout" {
			reject(w, http.StatusUnprocessableEntity, 1122, "Invalid template type or layout")
			return
		}
		if input.TemplateType == "Layout" {
			var fields map[string]json.RawMessage
			if json.Unmarshal(data, &fields) != nil {
				reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported template fields")
				return
			}
			for name := range fields {
				if strings.EqualFold(name, "Subject") || strings.EqualFold(name, "LayoutTemplate") {
					reject(w, http.StatusUnprocessableEntity, 1123, "A layout cannot specify a subject or another layout")
					return
				}
			}
		}
		if !validClientTemplateAlias(input.Alias) {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid template alias")
			return
		}
		if !validClientTemplateAlias(input.LayoutTemplate) {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid layout alias")
			return
		}
		template, identity, err := storage.CreateEmailClientTemplate(r.Context(), token.EnvironmentID, storage.EmailTemplate{
			Name: input.Name, Reference: input.Alias, Kind: input.TemplateType, LayoutReference: input.LayoutTemplate, Subject: input.Subject, Text: input.TextBody, HTML: input.HtmlBody,
		})
		if err != nil {
			rejectClientTemplateWrite(w, r, err, "create")
			return
		}
		respond(w, http.StatusOK, templateSummary(storage.EmailClientTemplateSummary{
			ID: template.ID, Name: template.Name, Reference: template.Reference, Revision: template.Revision, ClientID: identity.ClientID, Kind: template.Kind, LayoutID: template.LayoutID, LayoutReference: input.LayoutTemplate,
		}))
	})
}
