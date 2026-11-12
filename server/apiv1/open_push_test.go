package apiv1

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/push"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestOpenWorkspaceOTPNotificationsArePerDevice(t *testing.T) {
	oldDB, oldTenant, oldOpen, oldLocal, oldPush := config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.WebPush
	oldManager, oldSender := otpPush, makeOTPSender
	t.Cleanup(func() {
		config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.WebPush = oldDB, oldTenant, oldOpen, oldLocal, oldPush
		otpPush, makeOTPSender = oldManager, oldSender
	})
	config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth = filepath.Join(t.TempDir(), "push.db"), "", true, false
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	_, devicePublic, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	config.WebPush = push.Config{PublicKey: public, PrivateKey: private, Subject: "operator@example.test"}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	group, err := storage.CreateGroup(context.Background(), "Open notifications")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(context.Background(), group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(context.Background(), project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	environment := envs[0].ID
	type delivery struct{ endpoint, code string }
	delivered := make(chan delivery, 4)
	otpPush = newOTPPushManager()
	makeOTPSender = func(push.Config) func(context.Context, webpush.Subscription, string, string, string) error {
		return func(_ context.Context, subscription webpush.Subscription, _, _, code string) error {
			delivered <- delivery{subscription.Endpoint, code}
			return nil
		}
	}
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/environments/{env}/otp-notifications", EnvironmentOTPPush).Methods("GET", "POST", "DELETE")
	app := httptest.NewServer(websession.NewOpen("/").WrapOpen(router))
	defer app.Close()
	newClient := func() *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar, Timeout: 3 * time.Second}
	}
	first, second := newClient(), newClient()
	path := "/api/v1/environments/" + environment + "/otp-notifications"
	call := func(client *http.Client, method, origin, body string) int {
		t.Helper()
		r, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	body := func(device string) string {
		subscription := webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/" + device, Keys: webpush.Keys{P256dh: devicePublic, Auth: base64.RawURLEncoding.EncodeToString(auth)}}
		value, err := json.Marshal(map[string]any{"subscription": subscription, "activation": "0123456789abcdef0123456789abcdef"})
		if err != nil {
			t.Fatal(err)
		}
		return string(value)
	}
	for _, device := range []struct {
		client *http.Client
		name   string
	}{{first, "one"}, {second, "two"}} {
		if status := call(device.client, http.MethodGet, "", ""); status != http.StatusOK {
			t.Fatalf("device status returned %d", status)
		}
		if status := call(device.client, http.MethodPost, "https://other.example", body(device.name)); status != http.StatusForbidden {
			t.Fatalf("cross-origin subscription returned %d", status)
		}
		if status := call(device.client, http.MethodPost, app.URL, body(device.name)); status != http.StatusNoContent {
			t.Fatalf("device subscription returned %d", status)
		}
	}
	defer call(second, http.MethodDelete, app.URL, "")
	if _, err := storage.StoreSMSInEnvironment(context.Background(), environment, "a", "b", "OTP: 246810", "", ""); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case result := <-delivered:
			if result.code != "246810" {
				t.Fatalf("incorrect OTP delivered: %s", result.code)
			}
			seen[result.endpoint] = true
		case <-time.After(3 * time.Second):
			t.Fatal("both devices did not receive the OTP")
		}
	}
	if len(seen) != 2 {
		t.Fatal("OTP notifications were not separate per device")
	}
	if status := call(first, http.MethodDelete, app.URL, ""); status != http.StatusNoContent {
		t.Fatalf("disable returned %d", status)
	}
	if _, err := storage.StoreSMSInEnvironment(context.Background(), environment, "a", "b", "OTP: 135790", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-delivered:
		if result.code != "135790" || !strings.HasSuffix(result.endpoint, "/two") {
			t.Fatalf("OTP reached the wrong device: %+v", result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("remaining device did not receive the OTP")
	}
	select {
	case result := <-delivered:
		t.Fatalf("disabled device received an OTP: %+v", result)
	case <-time.After(100 * time.Millisecond):
	}
}
