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
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

var aiReadGateNumber atomic.Uint64

func TestAIRechecksAccessBeforeSendingCapture(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("devlab_ai_read_gate_%d", aiReadGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("AI read gate timed out")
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
	oldPassword, oldAI, oldCatalog := config.LocalAdminPassword, config.AI, config.AICatalog
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldWAL
		config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.Webroot, sessionManager = oldLocal, oldOpen, oldURL, oldRoot, oldManager
		config.LocalAdminPassword, config.AI, config.AICatalog = oldPassword, oldAI, oldCatalog
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "ai-before-send.db"))
	config.TenantID, config.DisableWAL, config.LocalAuth, config.OpenWorkspace = "", false, false, false
	config.LocalAdminPassword = "synthetic-admin-password"
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "AI before-send test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	otherProject, err := storage.CreateProject(ctx, group.ID, "Other project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	otherEnvs, err := storage.ListProjectEnvironments(ctx, otherProject.ID)
	if err != nil || len(otherEnvs) != 1 {
		t.Fatalf("other environment: %v", err)
	}
	env, otherEnv := envs[0].ID, otherEnvs[0].ID
	const username, password = "ai-reader", "synthetic-test-password"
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
	token, secret, err := storage.IssueServiceToken(ctx, env, "synthetic reader", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role}
	email := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: synthetic-marker\r\n\r\nsynthetic-marker email")
	emailID, err := storage.StoreInEnvironment(ctx, env, &email, nil)
	if err != nil {
		t.Fatal(err)
	}
	smsID, err := storage.StoreSMSInEnvironment(ctx, env, "sender", "recipient", "synthetic-marker SMS", "", "")
	if err != nil {
		t.Fatal(err)
	}
	hookID, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic", "", nil, []byte("synthetic-marker webhook"), "text/plain", "")
	if err != nil {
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
	// Test-only views pause content reads after the initial scope check.
	views := map[string]string{
		"mailbox_data":     `ID, ` + function + `(Email) AS Email, Compressed`,
		"sms_mailbox":      `Sort, ID, FromNumber, ToNumber, ` + function + `(Body) AS Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, Direction, OriginalSegments, FeedbackConfirmedAt, ScheduledAt, CanceledAt, ScheduledWork, ScheduledWorkNext, DeclaredMediaContentTypes, ForcedMMS, QueueState, MediaOrdinals`,
		"webhook_requests": `Sort, ID, Method, Path, Query, Headers, ` + function + `(Body) AS Body, BodySize, ContentType, SourceIP, Read, Created, Snippet, Authority, EscapedPath`,
	}
	for table, columns := range views {
		if _, err := database.Exec(`ALTER TABLE ` + table + ` RENAME TO ` + table + `_backing`); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`CREATE VIEW ` + table + ` AS SELECT ` + columns + ` FROM ` + table + `_backing`); err != nil {
			t.Fatal(err)
		}
	}
	var calls atomic.Int32
	var invalidPayload atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "synthetic-marker") {
			invalidPayload.Store(true)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"synthetic response"}}]}`))
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	type route struct{ kind, ownershipKind, id, action string }
	var routes []route
	for _, record := range []struct{ kind, ownershipKind, id string }{
		{"messages", "email", emailID}, {"sms", "sms", smsID}, {"webhooks", "webhook", hookID},
	} {
		for _, action := range []string{"summary", "test-ideas"} {
			routes = append(routes, route{record.kind, record.ownershipKind, record.id, action})
		}
	}
	path := func(route route) string {
		return "/api/v1/environments/" + env + "/" + route.kind + "/" + route.id + "/" + route.action
	}
	router := apiRoutes()
	for _, route := range routes {
		cases := []struct {
			name, mutation, restore string
			args, restoreArgs       []any
			service                 bool
		}{
			{"grant removed", `DELETE FROM project_memberships WHERE ProjectID = ? AND Issuer = ? AND Subject = ?`, `INSERT INTO project_memberships (ProjectID, Issuer, Subject, Role) VALUES (?, ?, ?, 'viewer')`, []any{project.ID, principal.Issuer, principal.Subject}, []any{project.ID, principal.Issuer, principal.Subject}, false},
			{"account disabled", `UPDATE local_users SET Disabled = 1 WHERE Username = ?`, `UPDATE local_users SET Disabled = 0 WHERE Username = ?`, []any{username}, []any{username}, false},
			{"session version changed", `UPDATE local_users SET Version = Version + 1 WHERE Username = ?`, `UPDATE local_users SET Version = Version - 1 WHERE Username = ?`, []any{username}, []any{username}, false},
			{"token revoked", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, `UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, []any{token.ID}, []any{token.ID}, true},
			{"token expired", `UPDATE service_tokens SET Expires = 0 WHERE ID = ?`, `UPDATE service_tokens SET Expires = ? WHERE ID = ?`, []any{token.ID}, []any{token.Expires.UnixMilli(), token.ID}, true},
			{"ownership changed", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = ? AND RecordID = ?`, `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = ? AND RecordID = ?`, []any{otherEnv, route.ownershipKind, route.id}, []any{env, route.ownershipKind, route.id}, false},
		}
		for _, tc := range cases {
			t.Run(route.kind+"/"+route.action+"/"+tc.name, func(t *testing.T) {
				request := func(requestCtx context.Context) *http.Request {
					if tc.service {
						requestCtx = websession.WithServicePrincipal(requestCtx, service)
					} else {
						requestCtx = websession.WithPrincipal(requestCtx, principal)
					}
					return httptest.NewRequest(http.MethodPost, path(route), nil).WithContext(requestCtx)
				}
				previous := calls.Load()
				before := httptest.NewRecorder()
				router.ServeHTTP(before, request(ctx))
				if before.Code != http.StatusOK || calls.Load() != previous+1 {
					t.Fatalf("authorized AI request failed: HTTP %d", before.Code)
				}
				arm()
				defer unblock()
				w := httptest.NewRecorder()
				done := make(chan struct{})
				go func() { router.ServeHTTP(w, request(ctx)); close(done) }()
				select {
				case <-entered:
				case <-done:
					t.Fatal("request completed before access changed")
				case <-time.After(5 * time.Second):
					t.Fatal("request did not reach the content gate")
				}
				updated, err := database.Exec(tc.mutation, tc.args...)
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
					t.Fatal("AI request did not finish after access changed")
				}
				if w.Code != http.StatusNotFound || calls.Load() != previous+1 {
					t.Errorf("provider was contacted after %s: HTTP %d, additional calls %d", tc.name, w.Code, calls.Load()-(previous+1))
				}
			})
		}
		t.Run(route.kind+"/"+route.action+"/canceled", func(t *testing.T) {
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			requestCtx = websession.WithPrincipal(requestCtx, principal)
			r := httptest.NewRequest(http.MethodPost, path(route), nil).WithContext(requestCtx)
			previous := calls.Load()
			arm()
			defer unblock()
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { router.ServeHTTP(w, r); close(done) }()
			select {
			case <-entered:
			case <-done:
				t.Fatal("request completed before cancellation")
			case <-time.After(5 * time.Second):
				t.Fatal("request did not reach the content gate")
			}
			cancel()
			unblock()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("request did not finish after cancellation")
			}
			if w.Code == http.StatusOK || calls.Load() != previous {
				t.Errorf("canceled request contacted the provider: HTTP %d", w.Code)
			}
		})
	}
	if invalidPayload.Load() {
		t.Error("authorized provider request lacked the selected synthetic content")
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
		t.Run(route.kind+"/"+route.action+"/bearer revoked", func(t *testing.T) {
			request, err := http.NewRequest(http.MethodPost, app.URL+path(route), nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Authorization", "Bearer "+secret)
			request.Header.Set("Origin", app.URL)
			previous := calls.Load()
			arm()
			defer unblock()
			type result struct {
				status int
				err    error
			}
			done := make(chan result, 1)
			go func() {
				response, err := http.DefaultClient.Do(request)
				if err != nil {
					done <- result{err: err}
					return
				}
				response.Body.Close()
				done <- result{status: response.StatusCode}
			}()
			select {
			case <-entered:
			case got := <-done:
				t.Fatalf("bearer request ended before revocation: HTTP %d, %v", got.status, got.err)
			case <-time.After(5 * time.Second):
				t.Fatal("bearer request did not reach the content gate")
			}
			if _, err := database.Exec(`UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, token.ID); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := database.Exec(`UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, token.ID); err != nil {
					t.Errorf("restore synthetic token: %v", err)
				}
			}()
			unblock()
			select {
			case got := <-done:
				if got.err != nil || got.status != http.StatusNotFound || calls.Load() != previous {
					t.Errorf("provider was contacted after bearer revocation: HTTP %d, %v", got.status, got.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("bearer request did not finish")
			}
		})
		t.Run(route.kind+"/"+route.action+"/sign-out", func(t *testing.T) {
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			form := url.Values{"username": {username}, "password": {password}}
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
			request, err := http.NewRequest(http.MethodPost, app.URL+path(route), nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Origin", app.URL)
			previous := calls.Load()
			arm()
			defer unblock()
			type result struct {
				status int
				err    error
			}
			done := make(chan result, 1)
			go func() {
				response, err := client.Do(request)
				if err != nil {
					done <- result{err: err}
					return
				}
				response.Body.Close()
				done <- result{status: response.StatusCode}
			}()
			select {
			case <-entered:
			case got := <-done:
				t.Fatalf("request ended before sign-out: HTTP %d, %v", got.status, got.err)
			case <-time.After(5 * time.Second):
				t.Fatal("request did not reach the content gate")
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
				t.Fatal("sign-out did not invalidate the session during the content read")
			}
			unblock()
			select {
			case got := <-done:
				if got.err != nil || got.status != http.StatusNotFound || calls.Load() != previous {
					t.Errorf("provider was contacted after sign-out: HTTP %d, %v", got.status, got.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("request did not finish after sign-out")
			}
			select {
			case got := <-logoutDone:
				if got.err != nil || got.status != http.StatusNoContent {
					t.Errorf("sign-out failed: HTTP %d, %v", got.status, got.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("sign-out did not finish")
			}
		})
	}
}
