// Package entadmin exposes HTTP admin surfaces for Studio enterprise P0
// (access control, invites, groups, audit CSV, orgs) — clean-room twin.
//
// Public sources:
//   - https://docs.hoppscotch.io/documentation/self-host/enterprise-edition/admin-dashboard
//   - https://docs.hoppscotch.io/documentation/self-host/enterprise-edition/user-groups
package entadmin

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/internal/accessctl"
	"github.com/coreydaley/messagepit/internal/auditlog"
	"github.com/coreydaley/messagepit/internal/entstore"
	"github.com/coreydaley/messagepit/internal/mailadapter"
)

// Sources cites EE admin docs.
func Sources() []string {
	return []string{
		"https://docs.hoppscotch.io/documentation/self-host/enterprise-edition/admin-dashboard",
		"https://docs.hoppscotch.io/documentation/self-host/enterprise-edition/user-groups",
	}
}

// Handler serves /v1/admin/* against an entstore-backed State.
type Handler struct {
	State *entstore.State
	DB    *entstore.DB
	// AdminToken when non-empty requires Bearer auth (mailadapter.BearerAuth).
	AdminToken string
}

// Mount registers routes on mux (prefix without trailing slash, e.g. "/v1/admin").
func (h *Handler) Mount(mux *http.ServeMux, prefix string) {
	prefix = strings.TrimSuffix(prefix, "/")
	mux.HandleFunc(prefix+"/access-control", h.accessControl)
	mux.HandleFunc(prefix+"/invites", h.invites)
	mux.HandleFunc(prefix+"/groups", h.groups)
	mux.HandleFunc(prefix+"/audit.csv", h.auditCSV)
	mux.HandleFunc(prefix+"/orgs", h.orgs)
}

func (h *Handler) auth(w http.ResponseWriter, r *http.Request) bool {
	return mailadapter.BearerAuth(w, r, h.AdminToken, "[entadmin]")
}

func (h *Handler) audit(actor, action, target, detail, outcome string) {
	e := auditlog.Event{Actor: actor, Action: action, Target: target, Detail: detail, Outcome: outcome}
	h.State.Audit.Append(e)
	if h.DB != nil && h.State.Audit.Enabled() {
		_ = h.DB.AppendAudit(e)
	}
}

func (h *Handler) accessControl(w http.ResponseWriter, r *http.Request) {
	mailadapter.LimitBody(w, r)
	if !h.auth(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, h.State.Access)
	case http.MethodPut:
		var s accessctl.Settings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, "invalid json")
			return
		}
		cfg, err := accessctl.ValidateSettings(s)
		if err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.State.Access = cfg
		if h.DB != nil {
			if err := h.DB.SaveAccessSettings(cfg); err != nil {
				mailadapter.JSONError(w, http.StatusInternalServerError, "persist failed")
				return
			}
		}
		h.audit(actorFrom(r), "settings.access_control", "", "", "success")
		writeJSON(w, http.StatusOK, cfg)
	default:
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *Handler) invites(w http.ResponseWriter, r *http.Request) {
	mailadapter.LimitBody(w, r)
	if !h.auth(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, h.State.Invites.Pending())
	case http.MethodPost:
		var body struct {
			Email     string `json:"email"`
			InvitedBy string `json:"invited_by"`
			Token     string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, "invalid json")
			return
		}
		inv, err := h.State.Invites.Add(body.Email, body.InvitedBy, body.Token)
		if err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB != nil {
			_ = h.DB.SaveInvites(h.State.Invites.Pending())
		}
		h.audit(body.InvitedBy, "user.invite", inv.Email, "", "success")
		writeJSON(w, http.StatusCreated, inv)
	case http.MethodDelete:
		email := r.URL.Query().Get("email")
		if err := h.State.Invites.Revoke(email); err != nil {
			mailadapter.JSONError(w, http.StatusNotFound, err.Error())
			return
		}
		if h.DB != nil {
			_ = h.DB.SaveInvites(h.State.Invites.Pending())
		}
		h.audit(actorFrom(r), "user.invite.revoke", email, "", "success")
		w.WriteHeader(http.StatusNoContent)
	default:
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *Handler) groups(w http.ResponseWriter, r *http.Request) {
	mailadapter.LimitBody(w, r)
	if !h.auth(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, h.State.Groups.List())
	case http.MethodPost:
		var body struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Role        string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, "invalid json")
			return
		}
		g, err := h.State.Groups.Create(body.ID, body.Name, body.Description, body.Role)
		if err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB != nil {
			_ = h.DB.SaveGroups(h.State.Groups.List())
		}
		h.audit(actorFrom(r), "group.create", g.ID, g.Role, "success")
		writeJSON(w, http.StatusCreated, g)
	default:
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *Handler) auditCSV(w http.ResponseWriter, r *http.Request) {
	if !h.auth(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="audit.csv"`)
	_ = h.State.Audit.WriteCSV(w)
}

func (h *Handler) orgs(w http.ResponseWriter, r *http.Request) {
	mailadapter.LimitBody(w, r)
	if !h.auth(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		o, p, m := h.State.Orgs.Snapshot()
		writeJSON(w, http.StatusOK, map[string]any{"orgs": o, "projects": p, "members": m})
	case http.MethodPost:
		var body struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, "invalid json")
			return
		}
		org, err := h.State.Orgs.CreateOrg(body.ID, body.Name)
		if err != nil {
			mailadapter.JSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB != nil {
			o, p, m := h.State.Orgs.Snapshot()
			_ = h.DB.SaveOrgs(o, p, m)
		}
		h.audit(actorFrom(r), "org.create", org.ID, "", "success")
		writeJSON(w, http.StatusCreated, org)
	default:
		mailadapter.JSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func actorFrom(r *http.Request) string {
	if a := strings.TrimSpace(r.Header.Get("X-Actor-Email")); a != "" {
		return strings.ToLower(a)
	}
	return "admin"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
