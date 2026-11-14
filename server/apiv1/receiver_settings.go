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

type receiverSetting struct {
	URL        string   `json:"url"`
	AllowedIPs []string `json:"allowed_ips"`
}

type receiverPolicyTarget struct {
	EnvironmentID string   `json:"environment_id"`
	URL           string   `json:"url"`
	AllowedIPs    []string `json:"allowed_ips"`
}

func receiverPolicyDocument(environmentID string, receivers []receiverSetting) ([]byte, error) {
	if receivers == nil {
		return nil, errors.New("missing receivers")
	}
	targets := make([]receiverPolicyTarget, 0, len(receivers))
	for _, receiver := range receivers {
		targets = append(targets, receiverPolicyTarget{environmentID, receiver.URL, receiver.AllowedIPs})
	}
	document, err := json.Marshal(struct {
		Targets []receiverPolicyTarget `json:"targets"`
	}{targets})
	if err != nil {
		return nil, err
	}
	_, err = callbackpolicy.Parse(document)
	return document, err
}

// Reject case variants that encoding/json would otherwise treat as the same field.
func validReceiverSettingsShape(data []byte) bool {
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
	receiverSettings(w, r, storage.WebhookReplayPolicy, config.ScopedWebhookReplayPolicyFile)
}

// IncomingEmailReceiverSettings manages approved incoming-email receivers.
func IncomingEmailReceiverSettings(w http.ResponseWriter, r *http.Request) {
	receiverSettings(w, r, storage.IncomingEmailPolicy, config.ScopedInboundEmailPolicyFile)
}

// IncomingSMSReceiverSettings manages approved incoming-SMS receivers.
func IncomingSMSReceiverSettings(w http.ResponseWriter, r *http.Request) {
	receiverSettings(w, r, storage.IncomingSMSPolicy, config.ScopedInboundSMSPolicyFile)
}

// SMSStatusReceiverSettings manages approved SMS status receivers.
func SMSStatusReceiverSettings(w http.ResponseWriter, r *http.Request) {
	receiverSettings(w, r, storage.SMSStatusPolicy, config.ScopedCallbackPolicyFile)
}

// EmailEventReceiverSettings manages approved simulated email event receivers.
func EmailEventReceiverSettings(w http.ResponseWriter, r *http.Request) {
	receiverSettings(w, r, storage.EmailEventPolicy, config.ScopedEmailCallbackPolicyFile)
}

func receiverSettings(w http.ResponseWriter, r *http.Request, kind storage.ReceiverPolicyKind, operatorFile string) {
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
	if operatorFile != "" {
		if r.Method != http.MethodGet {
			http.Error(w, "Receivers are managed by the operator", http.StatusConflict)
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
		document, present, err := storage.LoadManagedReceiverPolicy(r.Context(), kind, environment.ID)
		receivers := []receiverSetting{}
		if err == nil && present {
			var parsed struct {
				Targets []receiverPolicyTarget `json:"targets"`
			}
			_, err = callbackpolicy.Parse([]byte(document))
			if err == nil {
				err = json.Unmarshal([]byte(document), &parsed)
			}
			if err == nil {
				for _, item := range parsed.Targets {
					if item.EnvironmentID != environment.ID {
						err = storage.ErrInvalidReceiverSettings
						break
					}
					receivers = append(receivers, receiverSetting{item.URL, item.AllowedIPs})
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
			http.Error(w, "Receiver settings are unavailable", http.StatusServiceUnavailable)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Mode     string            `json:"mode"`
			Revision string            `json:"revision"`
			Targets  []receiverSetting `json:"targets"`
		}{"managed", managedSettingsRevision(document, present), receivers})
		return
	}
	const limit = callbackpolicy.MaxPolicyBytes + 1024
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil || !validReceiverSettingsShape(data) {
		http.Error(w, "Invalid receiver settings", http.StatusBadRequest)
		return
	}
	var input struct {
		Revision string            `json:"revision"`
		Targets  []receiverSetting `json:"targets"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Revision == "" {
		http.Error(w, "Invalid receiver settings", http.StatusBadRequest)
		return
	}
	document, err := receiverPolicyDocument(environment.ID, input.Targets)
	if err != nil {
		http.Error(w, "Invalid receiver settings", http.StatusBadRequest)
		return
	}
	previous, present, err := storage.LoadManagedReceiverPolicy(r.Context(), kind, environment.ID)
	if err != nil {
		http.Error(w, "Receiver settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if input.Revision != managedSettingsRevision(previous, present) {
		http.Error(w, "Receiver settings changed; reload and try again", http.StatusConflict)
		return
	}
	updated, err := storage.CompareAndSwapManagedReceiverPolicy(r.Context(), principal, kind, environment.ID, previous, present, string(document))
	if errors.Is(err, storage.ErrManagedSettingsAccess) || errors.Is(err, storage.ErrEnvironmentNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Receiver settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if !updated {
		http.Error(w, "Receiver settings changed; reload and try again", http.StatusConflict)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Mode     string            `json:"mode"`
		Revision string            `json:"revision"`
		Targets  []receiverSetting `json:"targets"`
	}{"managed", managedSettingsRevision(string(document), true), input.Targets})
}
