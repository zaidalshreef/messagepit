package apiv1

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

// observationOwner binds an observation to the authenticated identity that
// created it, without storing the identity itself in the observation table.
func observationOwner(r *http.Request) string {
	identity := ""
	if service, ok := websession.CurrentServicePrincipal(r.Context()); ok {
		identity = "service:" + service.ID
	} else if principal, ok := websession.CurrentPrincipal(r.Context()); ok {
		identity = fmt.Sprintf("user:%d:%s%s", len(principal.Issuer), principal.Issuer, principal.Subject)
	}
	if identity == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(hash[:])
}

// EnvironmentCorrelationObservation creates, reads, or deletes a short-lived
// observation using the existing environment read permission.
func EnvironmentCorrelationObservation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	owner := observationOwner(r)
	if owner == "" {
		http.NotFound(w, r)
		return
	}
	vars := mux.Vars(r)
	switch r.Method {
	case http.MethodPost:
		observation, err := storage.CreateCorrelationObservation(r.Context(), environment.ID, vars["correlation"], owner)
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusCreated, observation)
	case http.MethodGet:
		observation, err := storage.GetCorrelationObservation(r.Context(), environment.ID, vars["correlation"], owner, vars["observation"])
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, observation)
	case http.MethodDelete:
		if err := storage.DeleteCorrelationObservation(r.Context(), environment.ID, vars["correlation"], owner, vars["observation"]); err != nil {
			groupError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
