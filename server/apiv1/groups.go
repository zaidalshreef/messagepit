package apiv1

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func groupPrincipal(w http.ResponseWriter, r *http.Request, admin bool) (websession.Principal, bool) {
	principal, ok := websession.CurrentPrincipal(r.Context())
	if !ok {
		http.NotFound(w, r)
		return websession.Principal{}, false
	}
	if admin && !principal.Admin {
		http.Error(w, "Administrator access required", http.StatusForbidden)
		return websession.Principal{}, false
	}
	return principal, true
}

func groupJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func groupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrGroupNotFound):
		http.Error(w, "Group not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrGroupExists):
		http.Error(w, "Group already exists", http.StatusConflict)
	case errors.Is(err, storage.ErrGroupHasProjects):
		http.Error(w, "Group contains projects", http.StatusConflict)
	case errors.Is(err, storage.ErrProjectNotFound):
		http.Error(w, "Project not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrEnvironmentNotFound):
		http.Error(w, "Environment not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrProjectExists), errors.Is(err, storage.ErrEnvironmentExists):
		http.Error(w, "Project or environment already exists", http.StatusConflict)
	case errors.Is(err, storage.ErrGroupMembershipRequired):
		http.Error(w, "Group membership is required", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidProject):
		http.Error(w, "Invalid project or role", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidTokenRequest):
		http.Error(w, "Invalid service token request", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidRetention):
		http.Error(w, "Invalid retention policy", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidCorrelationID):
		http.Error(w, "Invalid correlation ID", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidCorrelationPage):
		http.Error(w, "Invalid page", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidCapturePage):
		http.Error(w, "Invalid page", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidEmailTag):
		http.Error(w, "Invalid email tag", http.StatusBadRequest)
	case errors.Is(err, storage.ErrEmailTagLimit):
		http.Error(w, "Email tag limit reached", http.StatusConflict)
	case errors.Is(err, storage.ErrInvalidEmailSuppressionChanges):
		http.Error(w, "Invalid recipient list", http.StatusBadRequest)
	case errors.Is(err, storage.ErrEmailSuppressionLimit):
		http.Error(w, "Recipient list limit reached", http.StatusConflict)
	case errors.Is(err, storage.ErrEmailSuppressionsUnavailable):
		http.Error(w, "Recipient list is unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, storage.ErrEmailStreamNotFound):
		http.Error(w, "Email stream not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrEmailStreamConflict), errors.Is(err, storage.ErrEmailStreamLimit):
		http.Error(w, "Email stream already exists, changed, or limit reached", http.StatusConflict)
	case errors.Is(err, storage.ErrInvalidEmailStream), errors.Is(err, storage.ErrEmailStreamDefault):
		http.Error(w, "Invalid email stream", http.StatusBadRequest)
	case errors.Is(err, storage.ErrEmailStreamsUnavailable):
		http.Error(w, "Email streams are unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, storage.ErrInvalidCorrelationKind):
		http.Error(w, "Invalid correlation kind", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidHTTPMock):
		http.Error(w, "Invalid HTTP mock rule", http.StatusBadRequest)
	case errors.Is(err, storage.ErrHTTPMockConflict):
		http.Error(w, "A rule already matches this method and path, or the rule limit was reached", http.StatusConflict)
	case errors.Is(err, storage.ErrHTTPMockChanged):
		http.Error(w, "HTTP mock changed since it was loaded", http.StatusConflict)
	case errors.Is(err, storage.ErrHTTPMockNotFound):
		http.Error(w, "HTTP mock not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrUnreadableHTTPMock):
		http.Error(w, "Unable to read stored HTTP mock", http.StatusInternalServerError)
	case errors.Is(err, storage.ErrInvalidEmailTemplate):
		http.Error(w, "Invalid email template", http.StatusBadRequest)
	case errors.Is(err, storage.ErrEmailTemplateNotFound):
		http.Error(w, "Email template not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrEmailTemplateChanged):
		http.Error(w, "Email template changed since it was loaded", http.StatusConflict)
	case errors.Is(err, storage.ErrEmailTemplateReference):
		http.Error(w, "Email template reference already used", http.StatusConflict)
	case errors.Is(err, storage.ErrEmailTemplateLimit):
		http.Error(w, "Email template limit reached", http.StatusConflict)
	case errors.Is(err, storage.ErrEmailTemplateLayout):
		http.Error(w, "Email layout unavailable", http.StatusBadRequest)
	case errors.Is(err, storage.ErrEmailLayoutInUse):
		http.Error(w, "Email layout is in use", http.StatusConflict)
	case errors.Is(err, storage.ErrUnreadableEmailTemplate):
		http.Error(w, "Unable to read stored email template", http.StatusInternalServerError)
	case errors.Is(err, storage.ErrTokenNotFound):
		http.Error(w, "Service token not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrRecordNotFound):
		http.Error(w, "Captured record not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrScheduledEmailNotFound):
		http.Error(w, "Scheduled email not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrUnreadableCapture):
		http.Error(w, "Unable to read stored capture data", http.StatusInternalServerError)
	case errors.Is(err, storage.ErrObservationNotFound):
		http.Error(w, "Observation not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrObservationCapacity):
		http.Error(w, "Observation capacity reached", http.StatusServiceUnavailable)
	case errors.Is(err, storage.ErrInvalidGroup):
		http.Error(w, "Invalid group or member", http.StatusBadRequest)
	case errors.Is(err, storage.ErrInvalidLocalUser):
		http.Error(w, "Username must use 3–64 lowercase letters, digits, dots, underscores or hyphens; password must be 12–72 bytes", http.StatusBadRequest)
	case errors.Is(err, storage.ErrLocalUserExists):
		http.Error(w, "Username already exists", http.StatusConflict)
	case errors.Is(err, storage.ErrLocalUserNotFound):
		http.Error(w, "Local user not found", http.StatusNotFound)
	case errors.Is(err, storage.ErrLocalAdministrator):
		http.Error(w, "Cannot disable the local administrator", http.StatusConflict)
	case errors.Is(err, storage.ErrLocalCredentials):
		http.Error(w, "Invalid credentials", http.StatusUnauthorized)
	default:
		http.Error(w, "Unable to process group request", http.StatusInternalServerError)
	}
}

func decodeGroupJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return false
	}
	return true
}

// CurrentUser returns the identity associated with the active session.
func CurrentUser(w http.ResponseWriter, r *http.Request) {
	principal, ok := groupPrincipal(w, r, false)
	if ok {
		groupJSON(w, http.StatusOK, principal)
	}
}

// AuditEvents lists recent management events for system administrators.
func AuditEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := groupPrincipal(w, r, true); !ok {
		return
	}
	start, _, limit := getStartLimit(r)
	events, err := storage.ListAuditEvents(r.Context(), start, limit)
	if err != nil {
		groupError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	groupJSON(w, http.StatusOK, struct {
		Events []storage.AuditEvent `json:"events"`
	}{events})
}

// Groups lists visible groups or creates a group for an administrator.
func Groups(w http.ResponseWriter, r *http.Request) {
	principal, ok := groupPrincipal(w, r, r.Method == http.MethodPost)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		groups, err := storage.ListGroups(r.Context(), principal.Issuer, principal.Subject, principal.Admin)
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Groups []storage.Group `json:"groups"`
		}{groups})
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if !decodeGroupJSON(w, r, &input) {
		return
	}
	group, err := storage.CreateGroup(r.Context(), input.Name)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, group)
}

// DeleteGroup removes a group and its memberships.
func DeleteGroup(w http.ResponseWriter, r *http.Request) {
	if _, ok := groupPrincipal(w, r, true); !ok {
		return
	}
	if err := storage.DeleteGroup(r.Context(), mux.Vars(r)["id"]); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GroupMembers lists members or updates membership for an administrator.
func GroupMembers(w http.ResponseWriter, r *http.Request) {
	principal, ok := groupPrincipal(w, r, r.Method != http.MethodGet)
	if !ok {
		return
	}
	id := mux.Vars(r)["id"]
	if r.Method == http.MethodGet {
		if !principal.Admin {
			member, err := storage.GroupMemberExists(r.Context(), id, principal.Issuer, principal.Subject)
			if err != nil {
				groupError(w, err)
				return
			}
			if !member {
				groupError(w, storage.ErrGroupNotFound)
				return
			}
		}
		members, err := storage.ListGroupMembers(r.Context(), id)
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Members []storage.GroupMember `json:"members"`
		}{members})
		return
	}
	var input struct {
		Subject string `json:"subject"`
		Issuer  string `json:"issuer"`
	}
	if !decodeGroupJSON(w, r, &input) {
		return
	}
	var err error
	if r.Method == http.MethodPost {
		if input.Issuer != "" && input.Issuer != principal.Issuer {
			http.Error(w, "Invalid issuer", http.StatusBadRequest)
			return
		}
		err = storage.AddGroupMember(r.Context(), id, principal.Issuer, input.Subject)
	} else {
		issuer := input.Issuer
		if issuer == "" {
			issuer = principal.Issuer
		}
		err = storage.RemoveGroupMember(r.Context(), id, issuer, input.Subject)
	}
	if err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
