package server

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/websocket"
)

func TestExpiredServiceTokenStopsNewAndOpenWebSocketUse(t *testing.T) {
	oldLocal, oldURL, oldAdmin, oldPassword := config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword
	oldDB, oldTenant, oldWebroot, oldManager := config.Database, config.TenantID, config.Webroot, sessionManager
	t.Cleanup(func() {
		config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword = oldLocal, oldURL, oldAdmin, oldPassword
		config.Database, config.TenantID, config.Webroot, sessionManager = oldDB, oldTenant, oldWebroot, oldManager
	})
	config.LocalAuth, config.LocalAdminUsername, config.LocalAdminPassword = true, "admin", "admin-test-password"
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "expiry.db"), "", "/"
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
	group, err := storage.CreateGroup(ctx, "WebSocket expiry")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"Project A", "Project B"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		projectEnvs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(projectEnvs) != 1 {
			t.Fatal("project fixture has no default environment")
		}
		envs = append(envs, projectEnvs[0].ID)
	}
	token, secret, err := storage.IssueServiceToken(ctx, envs[0], "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()
	dial := func(environment, value string) (*websocket.Conn, *http.Response, error) {
		t.Helper()
		headers := http.Header{"Authorization": []string{"Bearer " + value}}
		return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(app.URL, "http")+"/api/v1/environments/"+environment+"/events", headers)
	}
	if conn, response, err := dial(envs[1], secret); err == nil || response == nil || response.StatusCode != http.StatusNotFound {
		if conn != nil {
			conn.Close()
		}
		t.Fatal("service token opened another environment's event stream")
	}
	conn, _, err := dial(envs[0], secret)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := storage.StoreSMSInEnvironment(ctx, envs[0], "sender", "recipient", "synthetic message", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, message, err := conn.ReadMessage(); err != nil || string(message) != "changed" {
		t.Fatal("active token did not receive its environment's event")
	}

	// Move the synthetic token's expiry into the past so the test does not wait
	// for the minimum real token lifetime.
	db, err := sql.Open("sqlite", "file:"+config.Database+"?mode=rw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Expires = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), token.ID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, app.URL+"/api/v1/environments/"+envs[0]+"/messages", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired token accessed a new API request: %d", response.StatusCode)
	}
	if reopened, response, err := dial(envs[0], secret); err == nil || response == nil || response.StatusCode != http.StatusUnauthorized {
		if reopened != nil {
			reopened.Close()
		}
		t.Fatal("expired token opened a new WebSocket")
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, envs[0], "sender", "recipient", "after expiry", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, message, err := conn.ReadMessage()
	if err == nil {
		t.Fatalf("expired token received an event on its open WebSocket: %q", message)
	}
	if networkError, ok := err.(net.Error); ok && networkError.Timeout() {
		t.Fatal("expired token's WebSocket stayed open without rejecting the event")
	}
}
