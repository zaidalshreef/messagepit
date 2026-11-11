package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/internal/push"
)

func TestGenerateWebPushKeysProtectsExistingFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vapid.json")
	if err := generateWebPushKeys(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys struct {
		PublicKey  string `json:"public_key"`
		PrivateKey string `json:"private_key"`
	}
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	if err := (push.Config{PublicKey: keys.PublicKey, PrivateKey: keys.PrivateKey, Subject: "operator@example.test"}).Validate(); err != nil {
		t.Fatal("generated key pair is invalid")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("unexpected key file permissions: %v", err)
	}
	if err := generateWebPushKeys(path); !os.IsExist(err) {
		t.Fatal("existing key file was overwritten")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(data) {
		t.Fatal("existing key file changed")
	}
}
