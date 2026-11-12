package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedHTMLCheckStopsStylesheetFetch(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldManager := config.Database, config.TenantID, config.Webroot, sessionManager
	oldLocal, oldOpen, oldURL, oldPassword := config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.LocalAdminPassword
	oldAllow, oldBlock := config.AllowInternalHTTPRequests, config.BlockRemoteCSSAndFonts
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, sessionManager = oldDB, oldTenant, oldRoot, oldManager
		config.LocalAuth, config.OpenWorkspace, config.LocalPublicURL, config.LocalAdminPassword = oldLocal, oldOpen, oldURL, oldPassword
		config.AllowInternalHTTPRequests, config.BlockRemoteCSSAndFonts = oldAllow, oldBlock
	})
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "html-check.db"), "", "/"
	config.LocalAuth, config.OpenWorkspace = true, false
	config.LocalAdminPassword = "synthetic-admin-password"
	config.AllowInternalHTTPRequests, config.BlockRemoteCSSAndFonts = true, false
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
	const username, password = "html-reader", "synthetic-test-password"
	if err := storage.CreateLocalUser(ctx, username, password); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, username, password)
	if err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "HTML check cancellation")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()
	for _, mode := range []string{"request canceled", "signed out"} {
		t.Run(mode, func(t *testing.T) {
			started, canceled, release := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			css := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				started <- struct{}{}
				select {
				case <-r.Context().Done():
					canceled <- struct{}{}
				case <-release:
					w.Header().Set("Content-Type", "text/css")
					_, _ = w.Write([]byte("body { color: red; }"))
				}
			}))
			defer css.Close()
			defer unblock()
			email := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: synthetic\r\nContent-Type: text/html\r\n\r\n<html><head><link rel=\"stylesheet\" href=\"%s/synthetic.css\"></head><body>synthetic</body></html>", css.URL))
			id, err := storage.StoreInEnvironment(ctx, envs[0].ID, &email, nil)
			if err != nil {
				t.Fatal(err)
			}
			path := "/api/v1/environments/" + envs[0].ID + "/messages/" + id + "/html-check"
			type result struct {
				status int
				err    error
			}
			done := make(chan result, 1)
			var stop func()
			if mode == "request canceled" {
				requestCtx, cancel := context.WithCancel(ctx)
				defer cancel()
				r := httptest.NewRequest(http.MethodGet, path, nil).WithContext(websession.WithPrincipal(requestCtx, principal))
				go func() {
					w := httptest.NewRecorder()
					apiRoutes().ServeHTTP(w, r)
					done <- result{status: w.Code}
				}()
				stop = cancel
			} else {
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
				go func() {
					response, err := client.Get(app.URL + path)
					if err != nil {
						done <- result{err: err}
						return
					}
					_, err = io.Copy(io.Discard, response.Body)
					response.Body.Close()
					done <- result{status: response.StatusCode, err: err}
				}()
				stop = func() {
					request, err := http.NewRequest(http.MethodPost, app.URL+"/auth/logout", nil)
					if err != nil {
						t.Fatal(err)
					}
					request.Header.Set("Origin", app.URL)
					response, err := client.Do(request)
					if err != nil {
						t.Fatal(err)
					}
					response.Body.Close()
					if response.StatusCode != http.StatusNoContent {
						t.Fatalf("sign-out returned HTTP %d", response.StatusCode)
					}
				}
			}
			select {
			case <-started:
			case got := <-done:
				t.Fatalf("HTML check ended before fetching the stylesheet: HTTP %d, %v", got.status, got.err)
			case <-time.After(5 * time.Second):
				t.Fatal("HTML check did not fetch the synthetic stylesheet")
			}
			stop()
			select {
			case <-canceled:
			case <-time.After(2 * time.Second):
				unblock()
				<-done
				t.Fatal("stylesheet request continued after the user's request ended")
			}
			select {
			case got := <-done:
				if got.err != nil || got.status == http.StatusOK {
					t.Errorf("HTML check returned HTTP %d after cancellation: %v", got.status, got.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("HTML check did not finish after the stylesheet request stopped")
			}
		})
	}
}
