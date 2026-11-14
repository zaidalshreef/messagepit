package config

import (
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/push"
)

func TestOpenWorkspaceConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldEnvironment, oldDatabase := OpenWorkspace, LocalAuth, OpenCaptureEnvironment, Database
	oldAI, oldFile, oldCatalog, oldPassword := AI, AIProvidersFile, AICatalog, LocalAdminPassword
	oldPush := WebPush
	t.Cleanup(func() {
		OpenWorkspace, LocalAuth, OpenCaptureEnvironment, Database = oldOpen, oldLocal, oldEnvironment, oldDatabase
		AI, AIProvidersFile, AICatalog, LocalAdminPassword = oldAI, oldFile, oldCatalog, oldPassword
		WebPush = oldPush
	})
	OpenWorkspace, LocalAuth, OpenCaptureEnvironment, Database = true, false, "", ""
	LocalAdminPassword, AIProvidersFile = "", ""
	AI = ai.Config{BaseURL: "http://127.0.0.1:1234/v1", Model: "synthetic"}
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	WebPush = push.Config{PrivateKey: private, PublicKey: public, Subject: "operator@example.test"}
	if err := VerifyConfig(); err != nil || !WorkspaceEnabled() || SharedAuthEnabled() || !AICatalog.Enabled() {
		t.Fatalf("open workspace with AI rejected: %v", err)
	}
	LocalAuth = true
	if err := VerifyConfig(); err == nil {
		t.Fatal("local accounts and open workspace were enabled together")
	}
	LocalAuth, Database = false, "http://rqlite.example:4001"
	if err := VerifySharedDatabase(); err == nil {
		t.Fatal("open project workspace accepted nontransactional storage")
	}
	OpenWorkspace, Database, OpenCaptureEnvironment = false, "", "selected-environment"
	if err := VerifyConfig(); err == nil {
		t.Fatal("open capture environment was accepted outside open workspace")
	}
}

func TestOpenWorkspaceRejectsUnscopedPOP3Credentials(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldDatabase := OpenWorkspace, LocalAuth, Database
	t.Cleanup(func() { OpenWorkspace, LocalAuth, Database = oldOpen, oldLocal, oldDatabase })
	OpenWorkspace, LocalAuth, Database = true, false, ""
	if err := auth.SetPOP3Auth("synthetic:password"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "POP3 password authentication") {
		t.Fatalf("open workspace accepted unscoped POP3 credentials: %v", err)
	}
}
