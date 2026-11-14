package apiv1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"sync"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// Provider changes cannot complete while an in-process AI request is using a catalog.
var aiCatalogLock sync.RWMutex

func operatorManagedAI() bool {
	return config.AIProvidersFile != "" || config.AI.Enabled()
}

func effectiveAICatalog(ctx context.Context) (ai.Catalog, error) {
	if operatorManagedAI() {
		return config.AICatalog, nil
	}
	document, present, err := storage.LoadManagedAICatalog(ctx)
	if err != nil || !present {
		return config.AICatalog, err
	}
	return ai.ParseManagedCatalog([]byte(document), os.LookupEnv)
}

func managedSettingsRevision(document string, present bool) string {
	if !present {
		return "0"
	}
	digest := sha256.Sum256([]byte(document))
	return hex.EncodeToString(digest[:])
}

// AIProviderSettings reads or replaces the administrator-managed provider list.
func AIProviderSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	principal, ok := groupPrincipal(w, r, true)
	if !ok {
		return
	}
	if config.OpenWorkspace && r.Method != http.MethodGet && r.Header.Get("Origin") != "" && !websession.RequestOriginMatches(r) {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	if operatorManagedAI() {
		if r.Method != http.MethodGet {
			http.Error(w, "AI providers are managed by the operator", http.StatusConflict)
			return
		}
		if !currentEnvironmentIdentity(r.Context(), "", access.ReadMessages) {
			http.NotFound(w, r)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Mode      string            `json:"mode"`
			Revision  string            `json:"revision"`
			Providers []ai.ProviderInfo `json:"providers"`
		}{"external", "external", config.AICatalog.Providers()})
		return
	}
	if r.Method == http.MethodGet {
		document, present, err := storage.LoadManagedAICatalog(r.Context())
		providers := json.RawMessage(`[]`)
		if err == nil && present {
			var decoded struct {
				Providers json.RawMessage `json:"providers"`
			}
			if json.Unmarshal([]byte(document), &decoded) != nil || len(decoded.Providers) == 0 || string(decoded.Providers) == "null" {
				err = errors.New("invalid stored provider settings")
			} else {
				providers = decoded.Providers
			}
		}
		if !currentEnvironmentIdentity(r.Context(), "", access.ReadMessages) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "AI provider settings are unavailable", http.StatusServiceUnavailable)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Mode      string          `json:"mode"`
			Revision  string          `json:"revision"`
			Providers json.RawMessage `json:"providers"`
		}{"managed", managedSettingsRevision(document, present), providers})
		return
	}
	var input struct {
		Revision  string          `json:"revision"`
		Providers json.RawMessage `json:"providers"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, ai.MaxCatalogBytes+1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || input.Revision == "" || len(input.Providers) == 0 {
		http.Error(w, "Invalid AI provider settings", http.StatusBadRequest)
		return
	}
	document := `{"providers":` + string(input.Providers) + `}`
	if _, err := ai.ParseManagedCatalog([]byte(document), os.LookupEnv); err != nil {
		http.Error(w, "Invalid AI provider settings", http.StatusBadRequest)
		return
	}
	if !aiCatalogLock.TryLock() {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "AI requests are active; try again", http.StatusServiceUnavailable)
		return
	}
	defer aiCatalogLock.Unlock()
	previous, present, err := storage.LoadManagedAICatalog(r.Context())
	if err != nil {
		http.Error(w, "AI provider settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if input.Revision != managedSettingsRevision(previous, present) {
		http.Error(w, "AI provider settings changed; refresh and try again", http.StatusConflict)
		return
	}
	updated, err := storage.CompareAndSwapManagedAICatalog(r.Context(), principal, previous, present, document)
	if errors.Is(err, storage.ErrAISettingsAccess) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "AI provider settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if !updated {
		http.Error(w, "AI provider settings changed; refresh and try again", http.StatusConflict)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Mode      string          `json:"mode"`
		Revision  string          `json:"revision"`
		Providers json.RawMessage `json:"providers"`
	}{"managed", managedSettingsRevision(document, true), input.Providers})
}
