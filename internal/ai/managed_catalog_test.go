package ai

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestManagedCatalogSharesValidationAndCanBeDisabled(t *testing.T) {
	lookup := func(name string) (string, bool) { return "synthetic-key", name == "MP_AI_KEY_TEST" }
	document := `{"providers":[{"id":"local","name":"Local model","type":"local","base_url":"http://127.0.0.1:11434/v1","api_key_env":"MP_AI_KEY_TEST","models":[{"id":"model-one"}]}]}`
	catalog, err := ParseManagedCatalog([]byte(document), lookup)
	if err != nil || !catalog.Enabled() {
		t.Fatalf("valid managed catalog rejected: %v", err)
	}
	selected, ok := catalog.Select("local", "model-one")
	if !ok || selected.APIKey != "synthetic-key" || selected.Model != "model-one" {
		t.Fatal("managed provider did not resolve the approved model and server-side key")
	}
	public, err := json.Marshal(catalog.Providers())
	if err != nil || strings.Contains(string(public), "synthetic-key") || strings.Contains(string(public), "MP_AI_KEY_TEST") {
		t.Fatal("public choices exposed a credential or its environment reference")
	}
	if disabled, err := ParseManagedCatalog([]byte(`{"providers":[]}`), lookup); err != nil || disabled.Enabled() {
		t.Fatalf("explicitly disabling managed providers failed: %v", err)
	}
	for name, input := range map[string]string{
		"missing providers": `{}`,
		"null providers":    `{"providers":null}`,
		"raw API key":       strings.Replace(document, `"api_key_env":"MP_AI_KEY_TEST"`, `"api_key":"secret"`, 1),
		"missing key":       strings.Replace(document, "MP_AI_KEY_TEST", "MP_AI_KEY_MISSING", 1),
		"remote HTTP":       strings.Replace(document, "http://127.0.0.1:11434", "http://example.test", 1),
		"unknown field":     strings.Replace(document, `"id":"local"`, `"extra":true,"id":"local"`, 1),
		"trailing JSON":     document + `{}`,
		"too large":         strings.Repeat(" ", 128<<10) + document,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseManagedCatalog([]byte(input), lookup); err == nil || strings.Contains(err.Error(), "synthetic-key") {
				t.Fatal("unsafe managed catalog was accepted or leaked a key")
			}
		})
	}
}
