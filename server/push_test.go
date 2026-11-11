package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/push"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestOTPPushSubscriptionRequiresLocalSessionAndProjectAccess(t *testing.T) {
	oldLocal, oldURL, oldAdmin, oldPassword := config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword
	oldDB, oldTenant, oldRoot, oldManager, oldPush := config.Database, config.TenantID, config.Webroot, sessionManager, config.WebPush
	t.Cleanup(func() {
		config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword = oldLocal, oldURL, oldAdmin, oldPassword
		config.Database, config.TenantID, config.Webroot, sessionManager, config.WebPush = oldDB, oldTenant, oldRoot, oldManager, oldPush
	})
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
	config.LocalAuth, config.LocalAdminUsername, config.LocalAdminPassword = true, "admin", "admin-password-for-test"
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "push.db"), "", "/"
	config.WebPush = push.Config{PublicKey: public, PrivateKey: private, Subject: "operator@example.test"}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	app := httptest.NewUnstartedServer(nil)
	config.LocalPublicURL = "http://" + app.Listener.Addr().String()
	if err := InitSharedAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "alice", "alice-password-for-test"); err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Notification tests")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	makeEnvironment := func(name string, grant bool) string {
		t.Helper()
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if grant {
			if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, "alice", access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("default environment missing")
		}
		return environments[0].ID
	}
	allowed, denied := makeEnvironment("Allowed", true), makeEnvironment("Denied", false)
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()
	defer app.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := func(method, target, body, contentType string) (int, string) {
		t.Helper()
		request, err := http.NewRequest(method, app.URL+target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", app.URL)
		request.Header.Set("Content-Type", contentType)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(data)
	}
	path := "/api/v1/environments/" + allowed + "/otp-notifications"
	if status, _ := call(http.MethodGet, path, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous subscription status returned %d", status)
	}
	form := url.Values{"username": {"alice"}, "password": {"alice-password-for-test"}}
	if status, _ := call(http.MethodPost, "/auth/login", form.Encode(), "application/x-www-form-urlencoded"); status != http.StatusSeeOther {
		t.Fatalf("local login returned %d", status)
	}
	if status, _ := call(http.MethodGet, "/api/v1/environments/"+denied+"/otp-notifications", "", ""); status != http.StatusNotFound {
		t.Fatalf("ungranted environment returned %d", status)
	}
	if status, body := call(http.MethodGet, path, "", ""); status != http.StatusOK || !strings.Contains(body, public) || strings.Contains(body, private) || !strings.Contains(body, `"enabled":false`) {
		t.Fatal("push status did not protect configuration")
	}
	subscription := webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/fixture", Keys: webpush.Keys{P256dh: devicePublic, Auth: base64.RawURLEncoding.EncodeToString(auth)}}
	invalid := subscription
	invalid.Endpoint = "https://127.0.0.1/fixture"
	bad, _ := json.Marshal(map[string]any{"subscription": invalid, "activation": "0123456789abcdef0123456789abcdef"})
	if status, _ := call(http.MethodPost, path, string(bad), "application/json"); status != http.StatusBadRequest {
		t.Fatalf("unsafe destination returned %d", status)
	}
	body, _ := json.Marshal(map[string]any{"subscription": subscription, "activation": "0123456789abcdef0123456789abcdef"})
	if status, _ := call(http.MethodPost, path, string(body), "application/json"); status != http.StatusNoContent {
		t.Fatalf("valid subscription returned %d", status)
	}
	if status, body := call(http.MethodGet, path, "", ""); status != http.StatusOK || !strings.Contains(body, `"enabled":true`) || strings.Contains(body, subscription.Endpoint) {
		t.Fatal("subscription state exposed credentials or was not enabled")
	}
	if status, _ := call(http.MethodDelete, path, "", ""); status != http.StatusNoContent {
		t.Fatalf("disable returned %d", status)
	}
	if status, body := call(http.MethodGet, path, "", ""); status != http.StatusOK || !strings.Contains(body, `"enabled":false`) {
		t.Fatal("subscription did not stop")
	}
}
