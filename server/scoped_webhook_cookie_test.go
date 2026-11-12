package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestLocalWebhookCaptureDoesNotStoreBrowserSessionCookie(t *testing.T) {
	oldLocal, oldOpen, oldURL, oldAdmin, oldPassword := config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword
	oldDB, oldTenant, oldRoot, oldManager := config.Database, config.TenantID, config.Webroot, sessionManager
	t.Cleanup(func() {
		config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword = oldLocal, oldOpen, oldURL, oldAdmin, oldPassword
		config.Database, config.TenantID, config.Webroot, sessionManager = oldDB, oldTenant, oldRoot, oldManager
	})
	config.LocalAuth, config.OpenWorkspace, config.LocalAdminUsername, config.LocalAdminPassword = true, false, "admin", "synthetic-admin-password"
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "cookie.db"), "", "/"
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	app := httptest.NewUnstartedServer(nil)
	defer app.Close()
	config.LocalPublicURL = "http://" + app.Listener.Addr().String()
	ctx := context.Background()
	if err := InitSharedAuth(ctx); err != nil {
		t.Fatal(err)
	}
	if err := storage.CreateLocalUser(ctx, "cookie-viewer", "synthetic-viewer-password"); err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Cookie test")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "cookie-viewer"); err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Visible")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, "cookie-viewer", access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("synthetic project has no environment")
	}
	_, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()
	var cookieReceived atomic.Bool
	capture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("messagepit_session"); err == nil {
			cookieReceived.Store(true)
		}
		webhookd.CaptureHandler(w, r)
	}))
	defer capture.Close()
	newClient := func(user, password string) *http.Client {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Jar: jar, Timeout: 5 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		form := url.Values{"username": {user}, "password": {password}}
		r, err := http.NewRequest(http.MethodPost, app.URL+"/auth/login", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", app.URL)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusSeeOther {
			t.Fatalf("synthetic sign-in returned HTTP %d", response.StatusCode)
		}
		return client
	}
	admin := newClient("admin", "synthetic-admin-password")
	r, err := http.NewRequest(http.MethodPost, capture.URL+"/synthetic", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+secret)
	r.Header.Set("Proxy-Authorization", "Basic synthetic-proxy-marker")
	r.Header.Set("X-Trace", "synthetic-trace-marker")
	response, err := admin.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !cookieReceived.Load() {
		t.Fatal("the same-host capture did not receive the synthetic session cookie")
	}
	items, err := storage.ListEnvironmentWebhooks(envs[0].ID, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("captured webhook count=%d, error=%v", len(items), err)
	}
	stored, err := storage.GetWebhook(items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for name := range stored.Headers {
		if strings.EqualFold(name, "Cookie") || strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "Proxy-Authorization") {
			t.Fatal("the capture stored an authentication header")
		}
	}
	viewer := newClient("cookie-viewer", "synthetic-viewer-password")
	read, err := viewer.Get(app.URL + "/api/v1/environments/" + envs[0].ID + "/webhooks/" + items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Body.Close()
	data, err := io.ReadAll(read.Body)
	var detail struct{ Headers map[string][]string }
	if err != nil || read.StatusCode != http.StatusOK || json.Unmarshal(data, &detail) != nil || http.Header(detail.Headers).Get("X-Trace") != "synthetic-trace-marker" {
		t.Fatalf("viewer could not read the allowed header: HTTP %d", read.StatusCode)
	}
	for name := range detail.Headers {
		if strings.EqualFold(name, "Cookie") || strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "Proxy-Authorization") {
			t.Fatal("viewer received an authentication header")
		}
	}
}
