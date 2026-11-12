package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/auth"
)

func TestLocalAuthenticationConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldLocal, oldURL, oldPassword, oldDB, oldAI := LocalAuth, LocalPublicURL, LocalAdminPassword, Database, AI
	oldFile, oldCatalog := AIProvidersFile, AICatalog
	oldHTTP := AllowInsecureHTTP
	t.Cleanup(func() {
		LocalAuth, LocalPublicURL, LocalAdminPassword, Database, AI = oldLocal, oldURL, oldPassword, oldDB, oldAI
		AIProvidersFile, AICatalog = oldFile, oldCatalog
		AllowInsecureHTTP = oldHTTP
	})
	LocalAuth, LocalPublicURL, LocalAdminPassword, Database, AI = true, "http://127.0.0.1:8025", "", "", ai.Config{}
	AIProvidersFile = ""
	if err := VerifyConfig(); err != nil || !SharedAuthEnabled() {
		t.Fatalf("local authentication configuration rejected: %v", err)
	}
	LocalPublicURL = "http://remote.example"
	if err := VerifyConfig(); err == nil {
		t.Fatal("insecure remote local-login origin was accepted")
	}
	AllowInsecureHTTP = true
	if err := VerifyConfig(); err != nil {
		t.Fatalf("explicit remote HTTP configuration rejected: %v", err)
	}
	AllowInsecureHTTP = false
	LocalPublicURL = "https://sandbox.example"
	if err := auth.SetUIAuth("user:password"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatal("local authentication accepted conflicting UI credentials")
	}
	auth.UICredentials = nil
	Database = "https://rqlite.example:4001"
	if err := VerifySharedDatabase(); err == nil {
		t.Fatal("local project access accepted nontransactional storage")
	}
	Database = ""
	AI = ai.Config{BaseURL: "http://127.0.0.1:1234/v1", Model: "test"}
	if err := VerifyConfig(); err != nil {
		t.Fatalf("local shared access rejected valid optional AI configuration: %v", err)
	}
	LocalAuth, LocalAdminPassword, AI = false, "unexpected-secret", ai.Config{}
	if err := VerifyConfig(); err == nil {
		t.Fatal("bootstrap password was silently ignored while local authentication was disabled")
	}
}

func TestAIProviderCatalogRequiresSharedAuthentication(t *testing.T) {
	resetAuthentication(t)
	oldLocal, oldURL, oldPassword, oldDB := LocalAuth, LocalPublicURL, LocalAdminPassword, Database
	oldAI, oldFile, oldCatalog := AI, AIProvidersFile, AICatalog
	t.Cleanup(func() {
		LocalAuth, LocalPublicURL, LocalAdminPassword, Database = oldLocal, oldURL, oldPassword, oldDB
		AI, AIProvidersFile, AICatalog = oldAI, oldFile, oldCatalog
	})
	path := filepath.Join(t.TempDir(), "providers.json")
	contents := `{"providers":[{"id":"local","name":"Local","type":"local","base_url":"http://127.0.0.1:11434/v1","models":[{"id":"model"}]}]}`
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	AI, AIProvidersFile, LocalAuth, LocalAdminPassword, Database = ai.Config{}, path, false, "", ""
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "require shared authentication") {
		t.Fatalf("AI provider file was accepted without shared authentication: %v", err)
	}
	LocalAuth, LocalPublicURL = true, "http://127.0.0.1:8025"
	if err := VerifyConfig(); err != nil || !AICatalog.Enabled() {
		t.Fatalf("approved AI provider file was not loaded: %v", err)
	}
	AI = ai.Config{BaseURL: "https://legacy.example/v1", Model: "legacy"}
	if err := VerifyConfig(); err == nil {
		t.Fatal("provider file and legacy settings were accepted together")
	}
}
