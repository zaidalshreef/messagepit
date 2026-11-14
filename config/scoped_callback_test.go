package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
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

func TestScopedEmailCallbackPolicyConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldPolicy := OpenWorkspace, LocalAuth, ScopedEmailCallbackPolicyFile
	oldURL, oldSigning, oldKey := EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey
	t.Cleanup(func() {
		OpenWorkspace, LocalAuth, ScopedEmailCallbackPolicyFile = oldOpen, oldLocal, oldPolicy
		EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey = oldURL, oldSigning, oldKey
	})
	path := filepath.Join(t.TempDir(), "email-policy.json")
	if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	OpenWorkspace, LocalAuth, ScopedEmailCallbackPolicyFile = false, false, path
	EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey = "", "", nil
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "requires a project workspace") {
		t.Fatalf("standalone mode accepted an email callback policy: %v", err)
	}
	OpenWorkspace = true
	if err := VerifyConfig(); err != nil || emailWebhookKey != nil {
		t.Fatalf("unsigned email callbacks were rejected or generated a key: %v", err)
	}
	EmailWebhookSigningKey = "invalid base64"
	if err := VerifyConfig(); err == nil {
		t.Fatal("invalid scoped email signing key was accepted")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	EmailWebhookSigningKey = base64.StdEncoding.EncodeToString(der)
	if err := VerifyConfig(); err != nil || emailWebhookKey == nil || !emailWebhookKey.PublicKey.Equal(&key.PublicKey) {
		t.Fatalf("configured email signing key was not loaded: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"targets":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "invalid scoped email callback policy") {
		t.Fatalf("malformed email callback policy was accepted: %v", err)
	}
}

func TestManagedEmailEventSigningConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldPolicy := OpenWorkspace, LocalAuth, ScopedEmailCallbackPolicyFile
	oldURL, oldSigning, oldKey := EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey
	t.Cleanup(func() {
		OpenWorkspace, LocalAuth, ScopedEmailCallbackPolicyFile = oldOpen, oldLocal, oldPolicy
		EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey = oldURL, oldSigning, oldKey
	})
	OpenWorkspace, LocalAuth, ScopedEmailCallbackPolicyFile = true, false, ""
	EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey = "", "invalid", nil
	if err := VerifyConfig(); err == nil {
		t.Fatal("invalid managed email signing key was accepted")
	}
	for _, curve := range []struct {
		name  string
		curve elliptic.Curve
		valid bool
	}{{"P-256", elliptic.P256(), true}, {"P-384", elliptic.P384(), false}} {
		t.Run(curve.name, func(t *testing.T) {
			key, err := ecdsa.GenerateKey(curve.curve, rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			der, err := x509.MarshalECPrivateKey(key)
			if err != nil {
				t.Fatal(err)
			}
			EmailWebhookSigningKey = base64.StdEncoding.EncodeToString(der)
			err = VerifyConfig()
			if curve.valid && (err != nil || emailWebhookKey == nil || !emailWebhookKey.PublicKey.Equal(&key.PublicKey)) {
				t.Fatalf("managed signing key was not loaded: %v", err)
			}
			if !curve.valid && (err == nil || !strings.Contains(err.Error(), "P-256")) {
				t.Fatalf("unsupported managed signing curve accepted: %v", err)
			}
		})
	}
}

func TestScopedInboundSMSPolicyConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldPolicy := OpenWorkspace, LocalAuth, ScopedInboundSMSPolicyFile
	t.Cleanup(func() { OpenWorkspace, LocalAuth, ScopedInboundSMSPolicyFile = oldOpen, oldLocal, oldPolicy })
	path := filepath.Join(t.TempDir(), "inbound-policy.json")
	if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	OpenWorkspace, LocalAuth, ScopedInboundSMSPolicyFile = false, false, path
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "requires a project workspace") {
		t.Fatalf("standalone mode accepted an inbound SMS policy: %v", err)
	}
	OpenWorkspace = true
	if err := VerifyConfig(); err != nil {
		t.Fatalf("open workspace rejected a valid inbound SMS policy: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"targets":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "invalid scoped inbound SMS policy") {
		t.Fatalf("malformed inbound SMS policy was accepted: %v", err)
	}
}

func TestScopedInboundEmailPolicyConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldPolicy := OpenWorkspace, LocalAuth, ScopedInboundEmailPolicyFile
	t.Cleanup(func() { OpenWorkspace, LocalAuth, ScopedInboundEmailPolicyFile = oldOpen, oldLocal, oldPolicy })
	path := filepath.Join(t.TempDir(), "incoming-email-policy.json")
	if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	OpenWorkspace, LocalAuth, ScopedInboundEmailPolicyFile = false, false, path
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "requires a project workspace") {
		t.Fatalf("standalone mode accepted an incoming email policy: %v", err)
	}
	OpenWorkspace = true
	if err := VerifyConfig(); err != nil {
		t.Fatalf("open workspace rejected a valid incoming email policy: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"targets":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "invalid scoped inbound email policy") {
		t.Fatalf("malformed incoming email policy was accepted: %v", err)
	}
}

func TestScopedWebhookReplayPolicyConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal, oldPolicy := OpenWorkspace, LocalAuth, ScopedWebhookReplayPolicyFile
	t.Cleanup(func() { OpenWorkspace, LocalAuth, ScopedWebhookReplayPolicyFile = oldOpen, oldLocal, oldPolicy })
	path := filepath.Join(t.TempDir(), "replay-policy.json")
	if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	OpenWorkspace, LocalAuth, ScopedWebhookReplayPolicyFile = false, false, path
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "requires a project workspace") {
		t.Fatal("standalone accepted the scoped replay policy")
	}
	OpenWorkspace = true
	if err := VerifyConfig(); err != nil {
		t.Fatalf("valid replay policy was rejected: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"targets":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "invalid scoped webhook replay policy") {
		t.Fatal("invalid replay policy was accepted")
	}
}

func TestScopedPoliciesRejectAmbiguousConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldOpen, oldLocal := OpenWorkspace, LocalAuth
	oldSMS, oldEmail, oldIncomingSMS, oldIncomingEmail, oldReplay := ScopedCallbackPolicyFile, ScopedEmailCallbackPolicyFile, ScopedInboundSMSPolicyFile, ScopedInboundEmailPolicyFile, ScopedWebhookReplayPolicyFile
	oldURL, oldSigning, oldKey := EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey
	t.Cleanup(func() {
		OpenWorkspace, LocalAuth = oldOpen, oldLocal
		ScopedCallbackPolicyFile, ScopedEmailCallbackPolicyFile, ScopedInboundSMSPolicyFile, ScopedInboundEmailPolicyFile = oldSMS, oldEmail, oldIncomingSMS, oldIncomingEmail
		ScopedWebhookReplayPolicyFile = oldReplay
		EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey = oldURL, oldSigning, oldKey
	})
	OpenWorkspace, LocalAuth = true, false
	ScopedCallbackPolicyFile, ScopedEmailCallbackPolicyFile, ScopedInboundSMSPolicyFile, ScopedInboundEmailPolicyFile = "", "", "", ""
	ScopedWebhookReplayPolicyFile = ""
	EmailWebhookURL, EmailWebhookSigningKey, emailWebhookKey = "", "", nil
	path := filepath.Join(t.TempDir(), "policy.json")
	for _, tc := range []struct {
		name string
		file *string
	}{
		{"SMS status", &ScopedCallbackPolicyFile},
		{"email events", &ScopedEmailCallbackPolicyFile},
		{"incoming SMS", &ScopedInboundSMSPolicyFile},
		{"incoming email", &ScopedInboundEmailPolicyFile},
		{"webhook replay", &ScopedWebhookReplayPolicyFile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*tc.file = path
			defer func() { *tc.file = "" }()
			if err := os.WriteFile(path, []byte(`{"targets":[],"TARGETS":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := VerifyConfig(); err == nil || !strings.Contains(err.Error(), "policy") {
				t.Fatalf("ambiguous policy was accepted: %v", err)
			}
			if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := VerifyConfig(); err != nil {
				t.Fatalf("corrected policy was rejected: %v", err)
			}
		})
	}
}
