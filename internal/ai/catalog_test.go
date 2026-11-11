package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCatalog(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "providers.json")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCatalogSelectsOnlyApprovedModelsAndHidesSecrets(t *testing.T) {
	path := writeCatalog(t, `{"providers":[
		{"id":"mim","name":"MIM AI","type":"api","base_url":"https://ai.example/v1/models","api_key_env":"MP_AI_KEY_MIM","models":[{"id":"model","name":"Qwen","disable_thinking":true},{"id":"other","name":"Other"}]},
		{"id":"local","name":"Local AI","type":"local","base_url":"http://127.0.0.1:11434/v1","models":[{"id":"local-model","name":"Local model"}]}
	]}`)
	lookup := func(name string) (string, bool) { return "private-test-key", name == "MP_AI_KEY_MIM" }
	catalog, err := LoadCatalog(path, Config{}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	providers := catalog.Providers()
	if !catalog.Enabled() || len(providers) != 2 || providers[0].ID != "mim" || providers[0].Destination != "https://ai.example" || len(providers[0].Models) != 2 {
		t.Fatalf("unexpected public catalog: %+v", providers)
	}
	public, err := json.Marshal(providers)
	if err != nil || strings.Contains(string(public), "private-test-key") || strings.Contains(string(public), "MP_AI_KEY_MIM") {
		t.Fatal("public catalog exposed a provider credential or its environment reference")
	}
	selected, ok := catalog.Select("mim", "model")
	if !ok || selected.BaseURL != "https://ai.example/v1/models" || selected.Model != "model" || selected.APIKey != "private-test-key" || !selected.DisableThinking {
		t.Fatal("approved model did not resolve to its configured provider")
	}
	local, ok := catalog.Select("local", "local-model")
	if !ok || local.BaseURL != "http://127.0.0.1:11434/v1" || local.APIKey != "" || local.DisableThinking {
		t.Fatal("local model did not resolve correctly")
	}
	for _, choice := range [][2]string{{"", ""}, {"mim", ""}, {"mim", "unapproved"}, {"unknown", "model"}} {
		if _, ok := catalog.Select(choice[0], choice[1]); ok {
			t.Fatalf("unapproved or ambiguous choice was accepted: %q %q", choice[0], choice[1])
		}
	}
	providers[0].Models[0].ID = "changed"
	if catalog.Providers()[0].Models[0].ID != "model" {
		t.Fatal("a public catalog mutation changed the approved models")
	}
}

func TestCatalogPreservesLegacySingleModel(t *testing.T) {
	legacy := Config{BaseURL: "https://ai.example/v1", Model: "legacy-model", APIKey: "private-test-key"}
	catalog, err := LoadCatalog("", legacy, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected, ok := catalog.Select("", "")
	if !ok || selected != legacy || len(catalog.Providers()) != 1 {
		t.Fatal("legacy single-model configuration was not preserved")
	}
	if _, err := LoadCatalog("", Config{}, nil); err != nil {
		t.Fatalf("disabled AI configuration was rejected: %v", err)
	}
}

func TestCatalogRejectsUnsafeOrAmbiguousConfiguration(t *testing.T) {
	valid := `{"providers":[{"id":"one","name":"One","type":"api","base_url":"https://ai.example/v1","models":[{"id":"model","name":"Model"}]}]}`
	tests := map[string]string{
		"invalid JSON":            `{`,
		"unknown field":           strings.Replace(valid, `"name":"One"`, `"name":"One","unexpected":true`, 1),
		"empty catalog":           `{"providers":[]}`,
		"duplicate provider":      `{"providers":[{"id":"one","name":"One","type":"api","base_url":"https://a.example/v1","models":[{"id":"a"}]},{"id":"one","name":"Two","type":"api","base_url":"https://b.example/v1","models":[{"id":"b"}]}]}`,
		"duplicate model":         `{"providers":[{"id":"one","name":"One","type":"api","base_url":"https://ai.example/v1","models":[{"id":"a"},{"id":"a"}]}]}`,
		"invalid provider ID":     strings.Replace(valid, `"id":"one"`, `"id":"../one"`, 1),
		"empty model list":        strings.Replace(valid, `[{"id":"model","name":"Model"}]`, `[]`, 1),
		"remote plaintext":        strings.Replace(valid, `https://ai.example`, `http://ai.example`, 1),
		"local non-loopback":      strings.Replace(strings.Replace(valid, `"type":"api"`, `"type":"local"`, 1), `https://ai.example`, `http://192.0.2.1`, 1),
		"unapproved environment":  strings.Replace(valid, `"models":`, `"api_key_env":"HOME","models":`, 1),
		"missing environment key": strings.Replace(valid, `"models":`, `"api_key_env":"MP_AI_KEY_MISSING","models":`, 1),
		"trailing JSON":           valid + `{}`,
		"oversized configuration": strings.Repeat(" ", 128<<10) + valid,
	}
	for name, contents := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := LoadCatalog(writeCatalog(t, contents), Config{}, func(string) (string, bool) { return "", false })
			if err == nil || strings.Contains(err.Error(), "private-test-key") {
				t.Fatalf("unsafe configuration was not safely rejected: %v", err)
			}
		})
	}
	if _, err := LoadCatalog(writeCatalog(t, valid), Config{BaseURL: "https://legacy.example/v1", Model: "legacy"}, nil); err == nil {
		t.Fatal("provider file and legacy settings were accepted together")
	}
	if _, err := LoadCatalog(filepath.Join(t.TempDir(), "missing.json"), Config{}, nil); err == nil {
		t.Fatal("missing provider file was accepted")
	}
}
