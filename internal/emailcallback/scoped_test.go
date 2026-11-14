package emailcallback

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScopedEmailCallbacksDeliverSignedOrderedEvents(t *testing.T) {
	oldDB, oldTenant, oldOpen, oldLocal, oldPolicy := config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile
	oldSigning, oldKey, oldDelay := config.EmailWebhookSigningKey, config.EmailWebhookPrivateKey(), config.EmailWebhookEventDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.ScopedEmailCallbackPolicyFile = oldDB, oldTenant, oldOpen, oldLocal, oldPolicy
		config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = oldSigning, oldDelay
		config.SetEmailWebhookPrivateKey(oldKey)
	})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth = filepath.Join(t.TempDir(), "email-events.db"), "", true, false
	config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = "configured-fixture", 0
	config.SetEmailWebhookPrivateKey(key)
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	events := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		signature, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Twilio-Email-Event-Webhook-Signature"))
		hash := sha256.Sum256(append([]byte(r.Header.Get("X-Twilio-Email-Event-Webhook-Timestamp")), body...))
		var payload []map[string]any
		if err != nil || !ecdsa.VerifyASN1(&key.PublicKey, hash[:], signature) || json.Unmarshal(body, &payload) != nil || len(payload) != 1 || r.Header.Get("X-MIM-DevLab-Simulation") != "true" {
			t.Error("callback signature, simulation label or payload was invalid")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		event, _ := payload[0]["event"].(string)
		events <- event
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(receiver.Close)
	path := filepath.Join(t.TempDir(), "policy.json")
	policy, _ := json.Marshal(map[string]any{"targets": []any{map[string]any{"environment_id": storage.LegacyEnvironmentID, "url": receiver.URL, "allowed_ips": []string{"127.0.0.1/32"}}}})
	if err := os.WriteFile(path, policy, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = path
	body := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nPrivate body")
	if _, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatal(err)
	}
	Start()
	for _, want := range []string{"processed", "delivered"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("callback %s was not delivered", want)
		}
	}
}
