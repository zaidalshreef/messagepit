package apiv1

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/push"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestOTPPushFromScopedCapturesAndPermissionRevocation(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldConfig := config.Database, config.TenantID, config.Webroot, config.WebPush
	oldManager, oldSender := otpPush, makeOTPSender
	defer func() {
		config.Database, config.TenantID, config.Webroot, config.WebPush = oldDB, oldTenant, oldRoot, oldConfig
		otpPush, makeOTPSender = oldManager, oldSender
	}()
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "push.db"), "", "/"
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
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "alice", "alice-password-for-test"); err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Push integration")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	makeEnvironment := func(name string, grant bool) (storage.Project, string) {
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
		return project, environments[0].ID
	}
	project, environment := makeEnvironment("Allowed", true)
	_, other := makeEnvironment("Other", false)
	delivered := make(chan string, 8)
	otpPush = newOTPPushManager()
	makeOTPSender = func(push.Config) func(context.Context, webpush.Subscription, string, string, string) error {
		return func(_ context.Context, _ webpush.Subscription, env, activation, code string) error {
			if env != environment || activation != "0123456789abcdef0123456789abcdef" {
				t.Error("incorrect environment or activation in push")
			}
			delivered <- code
			return nil
		}
	}
	app := httptest.NewUnstartedServer(nil)
	origin := "http://" + app.Listener.Addr().String()
	manager, err := websession.NewLocal(origin, "/", storage.AuthenticateLocalUser, storage.LocalUserActive)
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/environments/{env}/otp-notifications", EnvironmentOTPPush).Methods("GET", "POST", "DELETE")
	app.Config.Handler = manager.Wrap(router)
	app.Start()
	defer app.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := func(method, path, body, contentType string) int {
		t.Helper()
		request, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", origin)
		request.Header.Set("Content-Type", contentType)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	form := url.Values{"username": {"alice"}, "password": {"alice-password-for-test"}}
	if status := call(http.MethodPost, "/auth/login", form.Encode(), "application/x-www-form-urlencoded"); status != http.StatusSeeOther {
		t.Fatalf("sign in returned %d", status)
	}
	defer call(http.MethodPost, "/auth/logout", "", "")
	subscription := webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/fixture", Keys: webpush.Keys{P256dh: devicePublic, Auth: base64.RawURLEncoding.EncodeToString(auth)}}
	body, _ := json.Marshal(map[string]any{"subscription": subscription, "activation": "0123456789abcdef0123456789abcdef"})
	path := "/api/v1/environments/" + environment + "/otp-notifications"
	if status := call(http.MethodPost, path, string(body), "application/json"); status != http.StatusNoContent {
		t.Fatalf("subscribe returned %d", status)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, other, "a", "b", "OTP: 111111", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "OTP: 123456", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-delivered:
		if code != "123456" {
			t.Fatal("wrong scoped code was delivered")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("captured code was not delivered")
	}
	for _, body := range []string{
		"OTP: 004201\n@example.test #987654",
		"OTP: 123\n@example.test #004201",
		"OTP: 004201\n@example.test #००४२०१",
		"OTP: 004201\n@example.test  #987654",
		"OTP: 004201\n @example.test #987654",
		"OTP: 004201\n@example.test 987654",
	} {
		if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", body, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "Your Example code is 007321.\n@example.test #007321", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-delivered:
		if code != "007321" {
			t.Fatal("ambiguous or malformed footer produced a notification")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("valid footer code was not delivered")
	}
	offerEmail := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: One-time offer\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nPlease use the following code: 999999\r\n")
	if _, err := storage.StoreInEnvironment(ctx, environment, &offerEmail, nil); err != nil {
		t.Fatal(err)
	}
	senaeiEmail := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Senaei One-time Password\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nSenaei One-time Password\r\n\r\nPlease use the following code to complete your request: 004201\r\n")
	if _, err := storage.StoreInEnvironment(ctx, environment, &senaeiEmail, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-delivered:
		if code != "004201" {
			t.Fatal("wrong code was delivered for the Senaei email")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Senaei email code was not delivered")
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "OTP: 123456; رمز التحقق: ٦٥٤٣٢١", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "OTP: 123456; OTP: 654321", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "OTP: 123456; OTP: १२३४५६", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "Hotpot order 123456", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"OTP: 1234-5678", "رمز التحقق: ١٢٣٤\u200f٥٦٧٨", "OTP: ABC1234"} {
		if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", body, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "رمز التحقق: ٠٤٥٦٧٨", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-delivered:
		if code != "045678" {
			t.Fatal("ambiguous capture produced a notification")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("valid capture after ambiguous input was not delivered")
	}
	if err := storage.RevokeProjectRole(ctx, project.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "OTP: 999999", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-delivered:
		t.Fatal("ambiguous or revoked capture produced a push")
	case <-time.After(250 * time.Millisecond):
	}
}
