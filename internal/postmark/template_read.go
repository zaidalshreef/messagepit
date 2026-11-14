package postmark

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

type clientTemplateSummary struct {
	Active         bool
	TemplateID     int64 `json:"TemplateId"`
	Name           string
	Alias          *string
	TemplateType   string
	LayoutTemplate *string
}

func templateSummary(item storage.EmailClientTemplateSummary) clientTemplateSummary {
	var alias *string
	if item.Reference != "" && (item.Reference[0] < '0' || item.Reference[0] > '9') {
		value := item.Reference
		alias = &value
	}
	var layout *string
	if item.LayoutReference != "" {
		value := item.LayoutReference
		layout = &value
	}
	kind := item.Kind
	if kind == "" {
		kind = "Standard"
	}
	return clientTemplateSummary{Active: true, TemplateID: item.ClientID, Name: item.Name, Alias: alias, TemplateType: kind, LayoutTemplate: layout}
}

func parseTemplateListQuery(raw string) (int, int, string, string, error) {
	invalid := errors.New("invalid template query")
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, "", "", invalid
	}
	count, offset := 100, 0
	kind, layout := "", ""
	seen := make(map[string]bool)
	for key, entries := range values {
		name := strings.ToLower(key)
		if seen[name] || len(entries) != 1 || len(entries[0]) > 128 || !validText(entries[0]) {
			return 0, 0, "", "", invalid
		}
		seen[name] = true
		value := entries[0]
		switch name {
		case "count":
			count, err = strconv.Atoi(value)
		case "offset":
			offset, err = strconv.Atoi(value)
		case "templatetype":
			switch value {
			case "", "All":
			case "Standard", "Layout":
				kind = value
			default:
				return 0, 0, "", "", invalid
			}
		case "layouttemplate":
			if value != "" {
				if !storage.ValidEmailTemplateReference(value) || value[0] >= '0' && value[0] <= '9' {
					return 0, 0, "", "", invalid
				}
				layout = value
			}
		default:
			return 0, 0, "", "", invalid
		}
		if err != nil {
			return 0, 0, "", "", invalid
		}
	}
	if count < 1 || count > 500 || offset < 0 || offset > 10000 {
		return 0, 0, "", "", invalid
	}
	return count, offset, kind, layout, nil
}

func templateReadStopped(w http.ResponseWriter, r *http.Request) bool {
	if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Template read timed out; retry")
		return true
	}
	return r.Context().Err() != nil
}

func withTemplateRead(w http.ResponseWriter, r *http.Request, read func(storage.ServiceToken, *http.Request)) {
	w.Header().Set("Cache-Control", "no-store")
	if templateReadStopped(w, r) {
		return
	}
	token, err := readCredential(r)
	if templateReadStopped(w, r) {
		return
	}
	if err != nil {
		status := http.StatusUnauthorized
		if config.WorkspaceEnabled() {
			status, _ = serviceauth.CaptureError(err)
		}
		reject(w, status, 10, "Invalid service credential or environment")
		return
	}
	if !config.WorkspaceEnabled() {
		reject(w, http.StatusNotFound, 1101, "Template not found")
		return
	}
	select {
	case outboundReadSlots <- struct{}{}:
		defer func() { <-outboundReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Template read is busy; retry")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	read(token, r.WithContext(ctx))
}

// Recheck the credential and each returned record after loading response data.
func recheckTemplateRead(w http.ResponseWriter, r *http.Request, original storage.ServiceToken, serverID int64, items []storage.EmailClientTemplateSummary, detail *storage.EmailTemplate) bool {
	if templateReadStopped(w, r) {
		return false
	}
	current, err := readCredential(r)
	if templateReadStopped(w, r) {
		return false
	}
	if err != nil || current.ID != original.ID || current.EnvironmentID != original.EnvironmentID {
		reject(w, http.StatusNotFound, 1101, "Template not found")
		return false
	}
	if serverID == 0 {
		return true
	}
	var owned bool
	var ownershipErr error
	if detail == nil {
		owned, ownershipErr = storage.EmailClientTemplatesStillCurrent(r.Context(), original.EnvironmentID, serverID, items)
	} else {
		identity := storage.EmailTemplateClientIdentity{ServerID: serverID, ClientID: items[0].ClientID}
		owned, ownershipErr = storage.EmailClientTemplateStillCurrent(r.Context(), original.EnvironmentID, *detail, identity)
	}
	current, err = readCredential(r)
	if templateReadStopped(w, r) {
		return false
	}
	if err != nil || current.ID != original.ID || current.EnvironmentID != original.EnvironmentID || !owned && ownershipErr == nil {
		reject(w, http.StatusNotFound, 1101, "Template not found")
		return false
	}
	if ownershipErr != nil {
		reject(w, http.StatusInternalServerError, 101, "Unable to read templates")
		return false
	}
	return true
}

// ListClientTemplates lists local templates and layouts in the authorized environment.
func ListClientTemplates(w http.ResponseWriter, r *http.Request) {
	withTemplateRead(w, r, func(token storage.ServiceToken, r *http.Request) {
		count, offset, kind, layout, err := parseTemplateListQuery(r.URL.RawQuery)
		if err != nil {
			reject(w, http.StatusBadRequest, 300, "Invalid template query")
			return
		}
		items, total, serverID, err := storage.ListEmailClientTemplates(r.Context(), token.EnvironmentID, count, offset, kind, layout)
		if !recheckTemplateRead(w, r, token, serverID, items, nil) {
			return
		}
		if err != nil {
			if errors.Is(err, storage.ErrEnvironmentNotFound) {
				reject(w, http.StatusNotFound, 1101, "Template not found")
			} else {
				reject(w, http.StatusInternalServerError, 101, "Unable to read templates")
			}
			return
		}
		result := make([]clientTemplateSummary, 0, len(items))
		for _, item := range items {
			result = append(result, templateSummary(item))
		}
		respond(w, http.StatusOK, struct {
			TotalCount int
			Templates  []clientTemplateSummary
		}{total, result})
	})
}

// GetClientTemplate reads a local template by reference or client ID.
func GetClientTemplate(w http.ResponseWriter, r *http.Request) {
	withTemplateRead(w, r, func(token storage.ServiceToken, r *http.Request) {
		template, identity, err := storage.GetEmailClientTemplate(r.Context(), token.EnvironmentID, mux.Vars(r)["template"])
		item := storage.EmailClientTemplateSummary{ID: template.ID, Name: template.Name, Reference: template.Reference, Revision: template.Revision, ClientID: identity.ClientID, Kind: template.Kind, LayoutID: template.LayoutID, LayoutReference: template.LayoutReference}
		var items []storage.EmailClientTemplateSummary
		if err == nil {
			items = []storage.EmailClientTemplateSummary{item}
		}
		var detail *storage.EmailTemplate
		if err == nil {
			detail = &template
		}
		if !recheckTemplateRead(w, r, token, identity.ServerID, items, detail) {
			return
		}
		if err != nil {
			if errors.Is(err, storage.ErrEmailTemplateNotFound) {
				reject(w, http.StatusNotFound, 1101, "Template not found")
			} else {
				reject(w, http.StatusInternalServerError, 101, "Unable to read templates")
			}
			return
		}
		respond(w, http.StatusOK, struct {
			clientTemplateSummary
			Subject, HtmlBody, TextBody string
			AssociatedServerID          int64 `json:"AssociatedServerId"`
		}{templateSummary(item), template.Subject, template.HTML, template.Text, identity.ServerID})
	})
}
