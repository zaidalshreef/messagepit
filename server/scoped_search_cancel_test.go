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
	"os"
	"os/exec"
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

func TestScopedSearchCancellationAndAccessChanges(t *testing.T) {
	const childEnv = "MIM_DEVLAB_TEST_SLOW_SEARCH_CHILD"
	if os.Getenv(childEnv) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestScopedSearchCancellationAndAccessChanges$", "-test.v")
		command.Env = append(os.Environ(), childEnv+"=1")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated cancellation check failed: %v\n%s", err, output)
		}
		return
	}

	// The override is confined to this subprocess and makes real search SQL slow
	// enough to cancel after authorization, without modifying application code.
	entered := make(chan struct{}, 1)
	release := make(chan struct{}, 1)
	var slow atomic.Bool
	var hold atomic.Bool
	var target atomic.Value
	target.Store("")
	if err := sqlite.RegisterScalarFunction("like", 3, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if slow.Load() {
			if !strings.Contains(fmt.Sprint(args[1]), target.Load().(string)) {
				return int64(0), nil
			}
			select {
			case entered <- struct{}{}:
			default:
			}
			if hold.Load() {
				select {
				case <-release:
				case <-time.After(8 * time.Second):
					return nil, fmt.Errorf("search access gate timed out")
				}
			} else {
				time.Sleep(10 * time.Millisecond)
			}
		}
		return int64(1), nil
	}); err != nil {
		t.Fatal(err)
	}
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Cancellation test")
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
	for index := range 200 {
		message := []byte(fmt.Sprintf("From: a@example.test\r\nTo: b@example.test\r\nSubject: slow-marker email-signal %d\r\n\r\nSynthetic", index))
		if _, err := storage.StoreInEnvironment(ctx, env, &message, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.StoreSMSInEnvironment(ctx, env, "sms-signal", "b", "slow-marker", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.StoreWebhookInEnvironment(ctx, env, "webhook-signal", "/slow-marker", "", nil, []byte("synthetic"), "text/plain", ""); err != nil {
			t.Fatal(err)
		}
	}
	router := apiRoutes()
	for _, tc := range []struct{ path, signal, suffix string }{
		{"messages", "email-signal", ""},
		{"sms", "sms-signal", ""},
		{"webhooks", "webhook-signal", ""},
		{"messages", "email-signal", "&cursor="},
		{"sms", "sms-signal", "&cursor="},
		{"webhooks", "webhook-signal", "&cursor="},
		{"search", "email-signal", ""},
		{"search", "sms-signal", ""},
		{"search", "webhook-signal", ""},
	} {
		t.Run(tc.path+"/"+tc.signal+tc.suffix, func(t *testing.T) {
			for len(entered) > 0 {
				<-entered
			}
			target.Store(tc.signal)
			slow.Store(true)
			requestCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+"/"+tc.path+"?query=slow-marker"+tc.suffix, nil)
			r = r.WithContext(websession.WithPrincipal(requestCtx, websession.Principal{Admin: true}))
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { router.ServeHTTP(w, r); close(done) }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				slow.Store(false)
				cancel()
				<-done
				t.Fatal("the search query did not start")
			}
			cancel()
			timedOut := false
			select {
			case <-done:
			case <-time.After(time.Second):
				timedOut = true
			}
			slow.Store(false)
			if timedOut {
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("search did not finish after the test released it")
				}
				t.Error("search continued after the request was canceled")
			}
			if strings.Contains(w.Body.String(), "slow-marker") {
				t.Error("canceled search returned capture content")
			}
			probe, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			if _, err := storage.StoreSMSInEnvironment(probe, env, "a", "b", "probe", "", ""); err != nil {
				t.Fatalf("database was not released after cancellation: %v", err)
			}
		})
	}

	type accessCase struct {
		name      string
		principal *websession.Principal
		service   *websession.ServicePrincipal
		mutation  string
		args      []any
	}
	var cases []accessCase
	for _, kind := range []string{"role", "disabled", "version", "cursor-role"} {
		username := "search-" + kind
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
		case "role", "cursor-role":
			tc.mutation = `DELETE FROM project_memberships WHERE ProjectID = ? AND Issuer = ? AND Subject = ?`
			tc.args = []any{project.ID, principal.Issuer, principal.Subject}
		case "disabled":
			tc.mutation = `UPDATE local_users SET Disabled = 1 WHERE Username = ?`
			tc.args = []any{username}
		case "version":
			tc.mutation = `UPDATE local_users SET Version = Version + 1 WHERE Username = ?`
			tc.args = []any{username}
		}
		cases = append(cases, tc)
	}
	for _, kind := range []string{"revoked", "expired"} {
		token, _, err := storage.IssueServiceToken(ctx, env, "synthetic "+kind, access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		principal := websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role}
		mutation := `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`
		if kind == "expired" {
			mutation = `UPDATE service_tokens SET Expires = 0 WHERE ID = ?`
		}
		cases = append(cases, accessCase{name: kind, service: &principal, mutation: mutation, args: []any{token.ID}})
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run("search/access-"+tc.name, func(t *testing.T) {
			makeRequest := func() *http.Request {
				path := "/search?query=slow-marker"
				if tc.name == "cursor-role" {
					path = "/sms?query=slow-marker&cursor="
				}
				r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+path, nil)
				if tc.principal != nil {
					return r.WithContext(websession.WithPrincipal(r.Context(), *tc.principal))
				}
				return r.WithContext(websession.WithServicePrincipal(r.Context(), *tc.service))
			}
			before := httptest.NewRecorder()
			router.ServeHTTP(before, makeRequest())
			if before.Code != http.StatusOK {
				t.Fatalf("active identity could not search: HTTP %d", before.Code)
			}
			for len(entered) > 0 {
				<-entered
			}
			for len(release) > 0 {
				<-release
			}
			target.Store("sms-signal")
			hold.Store(true)
			slow.Store(true)
			defer func() {
				hold.Store(false)
				slow.Store(false)
				select {
				case release <- struct{}{}:
				default:
				}
			}()
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { router.ServeHTTP(w, makeRequest()); close(done) }()
			select {
			case <-entered:
			case <-done:
				t.Fatal("search completed before the access change")
			case <-time.After(5 * time.Second):
				t.Fatal("search did not reach the access gate")
			}
			updated, err := database.Exec(tc.mutation, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			if count, err := updated.RowsAffected(); err != nil || count != 1 {
				t.Fatalf("synthetic access change affected %d rows: %v", count, err)
			}
			hold.Store(false)
			slow.Store(false)
			release <- struct{}{}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("search did not finish after the access change")
			}
			if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "slow-marker") {
				t.Errorf("search returned data after %s: HTTP %d", tc.name, w.Code)
			}
		})
	}

	t.Run("search/access-sign-out", func(t *testing.T) {
		const username, password = "search-signout", "synthetic-test-password"
		if err := storage.CreateLocalUser(ctx, username, password); err != nil {
			t.Fatal(err)
		}
		if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, username); err != nil {
			t.Fatal(err)
		}
		if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, username, access.Viewer); err != nil {
			t.Fatal(err)
		}
		app := httptest.NewUnstartedServer(nil)
		defer app.Close()
		config.LocalAuth = true
		config.LocalPublicURL = "http://" + app.Listener.Addr().String()
		if err := InitSharedAuth(ctx); err != nil {
			t.Fatal(err)
		}
		app.Config.Handler = sessionManager.Wrap(apiRoutes())
		app.Start()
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
		for len(entered) > 0 {
			<-entered
		}
		for len(release) > 0 {
			<-release
		}
		target.Store("sms-signal")
		hold.Store(true)
		slow.Store(true)
		defer func() {
			hold.Store(false)
			slow.Store(false)
			select {
			case release <- struct{}{}:
			default:
			}
		}()
		type result struct {
			status int
			body   string
			err    error
		}
		searchDone := make(chan result, 1)
		go func() {
			response, err := client.Get(app.URL + "/api/v1/environments/" + env + "/search?query=slow-marker")
			if err != nil {
				searchDone <- result{err: err}
				return
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			searchDone <- result{status: response.StatusCode, body: string(body), err: err}
		}()
		select {
		case <-entered:
		case result := <-searchDone:
			t.Fatalf("search ended before sign-out: HTTP %d, %v", result.status, result.err)
		case <-time.After(5 * time.Second):
			t.Fatal("search did not reach the sign-out gate")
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
			probeCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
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
			t.Fatal("sign-out did not invalidate the session while search was waiting")
		}
		hold.Store(false)
		slow.Store(false)
		release <- struct{}{}
		select {
		case result := <-searchDone:
			if result.err != nil || result.status != http.StatusNotFound || strings.Contains(result.body, "slow-marker") {
				t.Errorf("search returned data after sign-out: HTTP %d, %v", result.status, result.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("search did not finish after sign-out")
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
