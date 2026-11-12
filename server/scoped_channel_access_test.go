package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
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
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

var channelAccessFunctionNumber atomic.Uint64

func TestScopedChannelReadsRecheckAccess(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("devlab_channel_access_gate_%d", channelAccessFunctionNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("channel access gate timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	arm := func() {
		for len(entered) > 0 {
			<-entered
		}
		for len(release) > 0 {
			<-release
		}
		armed.Store(true)
	}
	unblock := func() {
		armed.Store(false)
		select {
		case release <- struct{}{}:
		default:
		}
	}
	oldDB, oldTenant, oldWAL := config.Database, config.TenantID, config.DisableWAL
	oldLocal, oldOpen, oldURL, oldRoot, oldManager := config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.Webroot, sessionManager
	oldPassword := config.LocalAdminPassword
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldWAL
		config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.Webroot, sessionManager = oldLocal, oldOpen, oldURL, oldRoot, oldManager
		config.LocalAdminPassword = oldPassword
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "channel-access.db"))
	config.TenantID, config.DisableWAL, config.LocalAuth, config.OpenWorkspace = "", false, false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Channel access")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	env := envs[0].ID
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: synthetic-marker\r\n\r\nSynthetic body")
	if _, err := storage.StoreInEnvironment(ctx, env, &message, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, env, "a", "b", "synthetic-marker", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic-marker", "", nil, []byte("synthetic"), "text/plain", ""); err != nil {
		t.Fatal(err)
	}
	type accessCase struct {
		name                      string
		principal                 *websession.Principal
		service                   *websession.ServicePrincipal
		mutation, restore         string
		mutationArgs, restoreArgs []any
	}
	var cases []accessCase
	for _, kind := range []string{"role", "disabled", "version"} {
		username := "channel-" + kind
		const password = "synthetic-test-password"
		if err := storage.CreateLocalUser(ctx, username, password); err != nil {
			t.Fatal(err)
		}
		principal, err := storage.AuthenticateLocalUser(ctx, username, password)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
			t.Fatal(err)
		}
		if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Viewer); err != nil {
			t.Fatal(err)
		}
		tc := accessCase{name: kind, principal: &principal}
		switch kind {
		case "role":
			tc.mutation = `DELETE FROM project_memberships WHERE ProjectID = ? AND Issuer = ? AND Subject = ?`
			tc.mutationArgs = []any{project.ID, principal.Issuer, principal.Subject}
			tc.restore = `INSERT INTO project_memberships (ProjectID, Issuer, Subject, Role) VALUES (?, ?, ?, ?)`
			tc.restoreArgs = []any{project.ID, principal.Issuer, principal.Subject, "viewer"}
		case "disabled":
			tc.mutation, tc.restore = `UPDATE local_users SET Disabled = 1 WHERE Username = ?`, `UPDATE local_users SET Disabled = 0 WHERE Username = ?`
			tc.mutationArgs, tc.restoreArgs = []any{username}, []any{username}
		case "version":
			tc.mutation, tc.restore = `UPDATE local_users SET Version = Version + 1 WHERE Username = ?`, `UPDATE local_users SET Version = Version - 1 WHERE Username = ?`
			tc.mutationArgs, tc.restoreArgs = []any{username}, []any{username}
		}
		cases = append(cases, tc)
	}
	for _, kind := range []string{"revoked", "expired"} {
		token, _, err := storage.IssueServiceToken(ctx, env, "synthetic "+kind, access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		principal := websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role}
		tc := accessCase{name: kind, service: &principal}
		if kind == "revoked" {
			tc.mutation, tc.restore = `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, `UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`
			tc.mutationArgs, tc.restoreArgs = []any{token.ID}, []any{token.ID}
		} else {
			tc.mutation, tc.restore = `UPDATE service_tokens SET Expires = 0 WHERE ID = ?`, `UPDATE service_tokens SET Expires = ? WHERE ID = ?`
			tc.mutationArgs, tc.restoreArgs = []any{token.ID}, []any{token.Expires.UnixMilli(), token.ID}
		}
		cases = append(cases, tc)
	}
	const logoutUser, password = "channel-signout", "synthetic-test-password"
	if err := storage.CreateLocalUser(ctx, logoutUser, password); err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, logoutUser); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, logoutUser, access.Viewer); err != nil {
		t.Fatal(err)
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`ALTER TABLE message_ownership RENAME TO message_ownership_backing`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`CREATE VIEW message_ownership AS SELECT Kind, RecordID, ` + function + `(EnvironmentID) AS EnvironmentID FROM message_ownership_backing`); err != nil {
		t.Fatal(err)
	}
	type route struct{ name, suffix string }
	var routes []route
	for _, kind := range []string{"messages", "sms", "webhooks"} {
		routes = append(routes, route{kind + "/list", "/" + kind}, route{kind + "/search", "/" + kind + "?query=synthetic-marker"})
	}
	router := apiRoutes()
	for _, route := range routes {
		for _, tc := range cases {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				request := func(requestCtx context.Context) *http.Request {
					if tc.principal != nil {
						requestCtx = websession.WithPrincipal(requestCtx, *tc.principal)
					} else {
						requestCtx = websession.WithServicePrincipal(requestCtx, *tc.service)
					}
					return httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+route.suffix, nil).WithContext(requestCtx)
				}
				before := httptest.NewRecorder()
				router.ServeHTTP(before, request(ctx))
				if before.Code != http.StatusOK || !strings.Contains(before.Body.String(), "synthetic-marker") {
					t.Fatalf("active identity could not read its capture: HTTP %d", before.Code)
				}
				arm()
				defer unblock()
				w := httptest.NewRecorder()
				done := make(chan struct{})
				go func() { router.ServeHTTP(w, request(ctx)); close(done) }()
				select {
				case <-entered:
				case <-done:
					t.Fatal("read completed before the access change")
				case <-time.After(5 * time.Second):
					t.Fatal("read did not reach the access gate")
				}
				updated, err := database.Exec(tc.mutation, tc.mutationArgs...)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if _, err := database.Exec(tc.restore, tc.restoreArgs...); err != nil {
						t.Errorf("restore synthetic access: %v", err)
					}
				}()
				if count, err := updated.RowsAffected(); err != nil || count != 1 {
					t.Fatalf("synthetic access change affected %d rows: %v", count, err)
				}
				unblock()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("read did not finish after the access change")
				}
				if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-marker") {
					t.Errorf("read returned data after %s: HTTP %d", tc.name, w.Code)
				}
			})
		}
	}
	for _, route := range routes {
		t.Run(route.name+"/canceled", func(t *testing.T) {
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			requestCtx = websession.WithPrincipal(requestCtx, *cases[0].principal)
			r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+route.suffix, nil).WithContext(requestCtx)
			arm()
			defer unblock()
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { router.ServeHTTP(w, r); close(done) }()
			select {
			case <-entered:
			case <-done:
				t.Fatal("read completed before cancellation")
			case <-time.After(5 * time.Second):
				t.Fatal("read did not reach the cancellation gate")
			}
			cancel()
			unblock()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("read did not release the database after cancellation")
			}
			if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "synthetic-marker") {
				t.Errorf("canceled read returned capture data: HTTP %d", w.Code)
			}
			if _, err := storage.GetProjectEnvironment(ctx, env); err != nil {
				t.Fatalf("database was not usable after cancellation: %v", err)
			}
		})
	}

	app := httptest.NewUnstartedServer(nil)
	defer app.Close()
	config.LocalAuth, config.OpenWorkspace, config.Webroot = true, false, "/"
	config.LocalPublicURL = "http://" + app.Listener.Addr().String()
	if err := InitSharedAuth(ctx); err != nil {
		t.Fatal(err)
	}
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()
	for _, route := range routes {
		t.Run(route.name+"/sign-out", func(t *testing.T) {
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			form := url.Values{"username": {logoutUser}, "password": {password}}
			login, err := http.NewRequest(http.MethodPost, app.URL+"/auth/login", strings.NewReader(form.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			login.Header.Set("Origin", app.URL)
			login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response, err := client.Do(login)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusSeeOther {
				t.Fatalf("synthetic sign-in returned HTTP %d", response.StatusCode)
			}
			type result struct {
				status int
				body   string
				err    error
			}
			arm()
			defer unblock()
			done := make(chan result, 1)
			go func() {
				response, err := client.Get(app.URL + "/api/v1/environments/" + env + route.suffix)
				if err != nil {
					done <- result{err: err}
					return
				}
				defer response.Body.Close()
				body, err := io.ReadAll(response.Body)
				done <- result{status: response.StatusCode, body: string(body), err: err}
			}()
			select {
			case <-entered:
			case result := <-done:
				t.Fatalf("read ended before sign-out: HTTP %d, %v", result.status, result.err)
			case <-time.After(5 * time.Second):
				t.Fatal("read did not reach the sign-out gate")
			}
			logoutDone := make(chan result, 1)
			go func() {
				request, err := http.NewRequest(http.MethodPost, app.URL+"/auth/logout", nil)
				if err != nil {
					logoutDone <- result{err: err}
					return
				}
				request.Header.Set("Origin", app.URL)
				response, err := client.Do(request)
				if err != nil {
					logoutDone <- result{err: err}
					return
				}
				response.Body.Close()
				logoutDone <- result{status: response.StatusCode}
			}()
			invalidated := false
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				probeCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
				probe, err := http.NewRequestWithContext(probeCtx, http.MethodGet, app.URL+"/api/v1/me", nil)
				if err != nil {
					cancel()
					t.Fatal(err)
				}
				response, err := client.Do(probe)
				if err == nil {
					response.Body.Close()
					invalidated = response.StatusCode == http.StatusUnauthorized
				}
				cancel()
				if invalidated {
					break
				}
			}
			if !invalidated {
				t.Fatal("sign-out did not invalidate the session while the read was waiting")
			}
			unblock()
			select {
			case result := <-done:
				if result.err != nil || result.status != http.StatusNotFound || strings.Contains(result.body, "synthetic-marker") {
					t.Errorf("read returned data after sign-out: HTTP %d, %v", result.status, result.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("read did not finish after sign-out")
			}
			select {
			case result := <-logoutDone:
				if result.err != nil || result.status != http.StatusNoContent {
					t.Errorf("sign-out did not finish: HTTP %d, %v", result.status, result.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("sign-out did not finish")
			}
		})
	}
}
