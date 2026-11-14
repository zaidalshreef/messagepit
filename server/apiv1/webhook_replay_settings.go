package apiv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

type replayReceiver struct {
	URL        string   `json:"url"`
	AllowedIPs []string `json:"allowed_ips"`
}

type replayPolicyTarget struct {
	EnvironmentID string   `json:"environment_id"`
	URL           string   `json:"url"`
	AllowedIPs    []string `json:"allowed_ips"`
}

func replayPolicyDocument(environmentID string, receivers []replayReceiver) ([]byte, error) {
	if receivers == nil {
		return nil, errors.New("missing receivers")
	}
	targets := make([]replayPolicyTarget, 0, len(receivers))
	for _, receiver := range receivers {
		targets = append(targets, replayPolicyTarget{environmentID, receiver.URL, receiver.AllowedIPs})
	}
	document, err := json.Marshal(struct {
		Targets []replayPolicyTarget `json:"targets"`
	}{targets})
	if err != nil {
		return nil, err
	}
	_, err = callbackpolicy.Parse(document)
	return document, err
}

// Reject case variants that encoding/json would otherwise treat as the same field.
func validReplaySettingsShape(data []byte) bool {
	var root map[string]json.RawMessage
	if json.Unmarshal(data, &root) != nil || len(root) != 2 || len(root["revision"]) == 0 || len(root["targets"]) == 0 {
		return false
	}
	var targets []map[string]json.RawMessage
	if json.Unmarshal(root["targets"], &targets) != nil || targets == nil {
		return false
	}
	for _, target := range targets {
		if len(target) != 2 || len(target["url"]) == 0 || len(target["allowed_ips"]) == 0 {
			return false
		}
	}
	return true
}

// WebhookReplaySettings manages approved receivers for one project environment.
func WebhookReplaySettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	principal, ok := groupPrincipal(w, r, true)
	if !ok {
		return
	}
	environment, ok := environmentForRequest(w, r, access.ManageProject)
	if !ok {
		return
	}
	if config.OpenWorkspace && r.Method != http.MethodGet && r.Header.Get("Origin") != "" && !websession.RequestOriginMatches(r) {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	if config.ScopedWebhookReplayPolicyFile != "" {
		if r.Method != http.MethodGet {
			http.Error(w, "Replay receivers are managed by the operator", http.StatusConflict)
			return
		}
		if !currentEnvironmentIdentity(r.Context(), environment.ID, access.ManageProject) {
			http.NotFound(w, r)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Mode string `json:"mode"`
		}{"external"})
		return
	}
	if r.Method == http.MethodGet {
		document, present, err := storage.LoadManagedWebhookReplayPolicy(r.Context(), environment.ID)
		receivers := []replayReceiver{}
		if err == nil && present {
			var parsed struct {
				Targets []replayPolicyTarget `json:"targets"`
			}
			_, err = callbackpolicy.Parse([]byte(document))
			if err == nil {
				err = json.Unmarshal([]byte(document), &parsed)
			}
			if err == nil {
				for _, item := range parsed.Targets {
					if item.EnvironmentID != environment.ID {
						err = storage.ErrInvalidWebhookReplaySettings
						break
					}
					receivers = append(receivers, replayReceiver{item.URL, item.AllowedIPs})
				}
			}
		}
		if !currentEnvironmentIdentity(r.Context(), environment.ID, access.ManageProject) {
			http.NotFound(w, r)
			return
		}
		if _, ok := environmentForRequest(w, r, access.ManageProject); !ok {
			return
		}
		if err != nil {
			http.Error(w, "Replay receiver settings are unavailable", http.StatusServiceUnavailable)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Mode     string           `json:"mode"`
			Revision string           `json:"revision"`
			Targets  []replayReceiver `json:"targets"`
		}{"managed", managedSettingsRevision(document, present), receivers})
		return
	}
	const limit = callbackpolicy.MaxPolicyBytes + 1024
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil || !validReplaySettingsShape(data) {
		http.Error(w, "Invalid replay receiver settings", http.StatusBadRequest)
		return
	}
	var input struct {
		Revision string           `json:"revision"`
		Targets  []replayReceiver `json:"targets"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Revision == "" {
		http.Error(w, "Invalid replay receiver settings", http.StatusBadRequest)
		return
	}
	document, err := replayPolicyDocument(environment.ID, input.Targets)
	if err != nil {
		http.Error(w, "Invalid replay receiver settings", http.StatusBadRequest)
		return
	}
	previous, present, err := storage.LoadManagedWebhookReplayPolicy(r.Context(), environment.ID)
	if err != nil {
		http.Error(w, "Replay receiver settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if input.Revision != managedSettingsRevision(previous, present) {
		http.Error(w, "Replay receiver settings changed; reload and try again", http.StatusConflict)
		return
	}
	updated, err := storage.CompareAndSwapManagedWebhookReplayPolicy(r.Context(), principal, environment.ID, previous, present, string(document))
	if errors.Is(err, storage.ErrManagedSettingsAccess) || errors.Is(err, storage.ErrEnvironmentNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Replay receiver settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if !updated {
		http.Error(w, "Replay receiver settings changed; reload and try again", http.StatusConflict)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Mode     string           `json:"mode"`
		Revision string           `json:"revision"`
		Targets  []replayReceiver `json:"targets"`
	}{"managed", managedSettingsRevision(string(document), true), input.Targets})
}
