package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxCatalogBytes bounds both operator-managed and in-product catalogs.
const MaxCatalogBytes = 128 << 10

var (
	providerIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	keyEnvPattern     = regexp.MustCompile(`^MP_AI_KEY_[A-Z0-9_]{1,64}$`)
)

// ModelInfo is an approved model description safe to return to a user.
type ModelInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProviderInfo describes an approved destination without its credentials.
type ProviderInfo struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Type        string      `json:"type"`
	Destination string      `json:"destination"`
	Models      []ModelInfo `json:"models"`
}

type catalogProvider struct {
	info   ProviderInfo
	models map[string]Config
}

// Catalog holds administrator-approved models and their server-side settings.
type Catalog struct {
	providers []catalogProvider
	models    int
}

type catalogDocument struct {
	Providers []struct {
		ID                string `json:"id"`
		Name              string `json:"name"`
		Type              string `json:"type"`
		BaseURL           string `json:"base_url"`
		APIKeyEnv         string `json:"api_key_env"`
		AllowInsecureHTTP bool   `json:"allow_insecure_http"`
		Models            []struct {
			ID              string `json:"id"`
			Name            string `json:"name"`
			DisableThinking bool   `json:"disable_thinking"`
		} `json:"models"`
	} `json:"providers"`
}

// LoadCatalog reads an administrator-managed file or converts legacy settings.
// lookup is used only for explicitly named MP_AI_KEY_ environment variables.
func LoadCatalog(path string, legacy Config, lookup func(string) (string, bool)) (Catalog, error) {
	if path == "" {
		if !legacy.Enabled() {
			return Catalog{}, nil
		}
		if err := legacy.Validate(); err != nil {
			return Catalog{}, err
		}
		u, _ := url.Parse(legacy.BaseURL)
		kind := "api"
		if loopbackHost(u.Hostname()) {
			kind = "local"
		}
		info := ProviderInfo{ID: "default", Name: "Configured AI", Type: kind, Destination: u.Scheme + "://" + u.Host,
			Models: []ModelInfo{{ID: legacy.Model, Name: legacy.Model}}}
		return Catalog{providers: []catalogProvider{{info: info, models: map[string]Config{legacy.Model: legacy}}}, models: 1}, nil
	}
	if legacy.Enabled() {
		return Catalog{}, errors.New("AI provider file cannot be combined with single-model settings")
	}
	if strings.TrimSpace(path) != path {
		return Catalog{}, errors.New("invalid AI provider file path")
	}
	file, err := os.Open(path)
	if err != nil {
		return Catalog{}, fmt.Errorf("open AI provider file: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxCatalogBytes+1))
	if err != nil || len(data) > MaxCatalogBytes {
		return Catalog{}, errors.New("AI provider file is unreadable or too large")
	}
	return parseCatalog(data, lookup, false)
}

// ParseManagedCatalog validates a managed catalog; an explicit empty list disables AI.
func ParseManagedCatalog(data []byte, lookup func(string) (string, bool)) (Catalog, error) {
	if len(data) > MaxCatalogBytes {
		return Catalog{}, errors.New("AI provider catalog is too large")
	}
	return parseCatalog(data, lookup, true)
}

func parseCatalog(data []byte, lookup func(string) (string, bool), allowEmpty bool) (Catalog, error) {
	var document catalogDocument
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return Catalog{}, errors.New("invalid AI provider file")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return Catalog{}, errors.New("invalid AI provider file")
	}
	if document.Providers == nil || (!allowEmpty && len(document.Providers) == 0) || len(document.Providers) > 16 {
		return Catalog{}, errors.New("AI provider file must contain 1 to 16 providers")
	}
	if lookup == nil {
		lookup = os.LookupEnv
	}
	var catalog Catalog
	seen := make(map[string]bool)
	for _, provider := range document.Providers {
		if !providerIDPattern.MatchString(provider.ID) || seen[provider.ID] || !validConfigText(provider.Name, 100) || len(provider.Models) == 0 || len(provider.Models) > 32 {
			return Catalog{}, errors.New("invalid or duplicate AI provider")
		}
		seen[provider.ID] = true
		key := ""
		if provider.APIKeyEnv != "" {
			if !keyEnvPattern.MatchString(provider.APIKeyEnv) {
				return Catalog{}, errors.New("invalid AI provider credential reference")
			}
			var found bool
			key, found = lookup(provider.APIKeyEnv)
			if !found || key == "" {
				return Catalog{}, errors.New("AI provider credential is missing")
			}
		}
		base := Config{BaseURL: provider.BaseURL, APIKey: key, AllowInsecureHTTP: provider.AllowInsecureHTTP}
		parsed, err := url.Parse(provider.BaseURL)
		if err != nil || parsed.Host == "" || (provider.Type != "api" && provider.Type != "local") {
			return Catalog{}, errors.New("invalid AI provider destination")
		}
		entry := catalogProvider{info: ProviderInfo{ID: provider.ID, Name: provider.Name, Type: provider.Type,
			Destination: parsed.Scheme + "://" + parsed.Host}, models: make(map[string]Config)}
		for _, model := range provider.Models {
			name := model.Name
			if name == "" {
				name = model.ID
			}
			if !validConfigText(model.ID, 200) || !validConfigText(name, 100) {
				return Catalog{}, errors.New("invalid AI model")
			}
			if _, exists := entry.models[model.ID]; exists {
				return Catalog{}, errors.New("duplicate AI model")
			}
			selection := base
			selection.Model, selection.DisableThinking = model.ID, model.DisableThinking
			if err := selection.Validate(); err != nil {
				return Catalog{}, fmt.Errorf("invalid AI provider configuration: %w", err)
			}
			entry.models[model.ID] = selection
			entry.info.Models = append(entry.info.Models, ModelInfo{ID: model.ID, Name: name})
			catalog.models++
		}
		catalog.providers = append(catalog.providers, entry)
	}
	return catalog, nil
}

func validConfigText(value string, limit int) bool {
	if value == "" || len(value) > limit || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return false
	}
	return !strings.ContainsFunc(value, unicode.IsControl)
}

func loopbackHost(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// Enabled reports whether at least one approved model is configured.
func (c Catalog) Enabled() bool { return c.models > 0 }

// Providers returns a copy containing no server-side credentials.
func (c Catalog) Providers() []ProviderInfo {
	providers := make([]ProviderInfo, 0, len(c.providers))
	for _, provider := range c.providers {
		info := provider.info
		info.Models = append([]ModelInfo(nil), provider.info.Models...)
		providers = append(providers, info)
	}
	return providers
}

// Select resolves an approved choice. An empty choice is valid only for one model.
func (c Catalog) Select(providerID, modelID string) (Config, bool) {
	if providerID == "" && modelID == "" && c.models == 1 {
		providerID = c.providers[0].info.ID
		modelID = c.providers[0].info.Models[0].ID
	}
	for _, provider := range c.providers {
		if provider.info.ID == providerID {
			model, ok := provider.models[modelID]
			return model, ok
		}
	}
	return Config{}, false
}
