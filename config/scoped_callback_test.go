package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedCallbackPolicyConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldPolicy := OpenWorkspace, LocalAuth, ScopedCallbackPolicyFile
	t.Cleanup(func() { OpenWorkspace, LocalAuth, ScopedCallbackPolicyFile = oldOpen, oldLocal, oldPolicy })
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	OpenWorkspace, LocalAuth, ScopedCallbackPolicyFile = false, false, path
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "requires a project workspace") {
		t.Fatalf("standalone mode accepted a scoped callback policy: %v", err)
	}
	OpenWorkspace = true
	if err := VerifyConfig(); err != nil {
		t.Fatalf("open workspace rejected a valid policy: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"targets":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "invalid scoped callback policy") {
		t.Fatalf("malformed policy was accepted: %v", err)
	}
}
