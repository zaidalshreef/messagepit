package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/mail"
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

var recordAccessFunctionNumber atomic.Uint64

func TestScopedRecordReadsRecheckAccess(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("devlab_record_access_gate_%d", recordAccessFunctionNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("record access gate timed out")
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
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "record-access.db"))
	config.TenantID, config.DisableWAL, config.LocalAuth, config.OpenWorkspace = "", false, false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Record access")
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
	const username, password = "record-reader", "synthetic-test-password"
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
	token, _, err := storage.IssueServiceToken(ctx, env, "synthetic reader", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role}
	email := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: synthetic-marker\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=fixture\r\n\r\n--fixture\r\nContent-Type: multipart/alternative; boundary=alternatives\r\n\r\n--alternatives\r\nContent-Type: text/plain\r\n\r\nsynthetic-marker\r\n--alternatives\r\nContent-Type: text/html\r\n\r\n<html><body><p>synthetic-marker</p></body></html>\r\n--alternatives\r\nContent-Type: text/x-amp-html; charset=utf-8\r\n\r\n<html>amp-private-only</html>\r\n--alternatives--\r\n--fixture\r\nContent-Type: image/gif; name=logo.gif\r\nContent-Disposition: inline; filename=logo.gif\r\nContent-ID: <logo@example.test>\r\nContent-Transfer-Encoding: base64\r\n\r\nR0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==\r\n--fixture\r\nContent-Type: text/plain; name=synthetic-marker.txt\r\nContent-Disposition: attachment; filename=synthetic-marker.txt\r\n\r\nsynthetic-marker attachment\r\n--fixture--\r\n")
	const privateBlindAddress = "bcc-sensitive-only@example.test"
	emailIDs, err := storage.StoreEmailCapturesInEnvironment(ctx, env, []storage.EmailCapture{{
		Body: email, BlindCopies: []mail.Address{{Address: privateBlindAddress}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(emailIDs) != 1 {
		t.Fatal("synthetic email capture was not stored")
	}
	emailID := emailIDs[0]
	message, err := storage.ReadMessage(emailID)
	if err != nil || len(message.Attachments) != 1 || len(message.Inline) != 1 {
		t.Fatal("synthetic email attachment was not stored")
	}
	const smsMediaURL = "https://media.example.test/private-media?token=media-sensitive-only"
	smsID, err := storage.StoreSMSWithCallbackInEnvironment(ctx, env, "sender", "recipient", "synthetic-marker", "", "", smsMediaURL)
	if err != nil {
		t.Fatal(err)
	}
	hookID, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic-marker", "", nil, []byte(`{"marker":"synthetic-marker"}`), "application/json", "")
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
	if _, err := database.Exec(`INSERT INTO email_callback_reports (ID, RecordID, EnvironmentID, State, Attempts, Updated) VALUES ('synthetic-email-callback', ?, ?, 'pending', '[]', 1)`, emailID, env); err != nil {
		t.Fatal(err)
	}
	// Test-only views pause the content read after the initial authorization.
	views := map[string]string{
		"mailbox_data":           `ID, ` + function + `(Email) AS Email, Compressed`,
		"sms_mailbox":            `Sort, ID, FromNumber, ToNumber, ` + function + `(Body) AS Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, Direction, OriginalSegments, FeedbackConfirmedAt, ScheduledAt, CanceledAt, ScheduledWork, ScheduledWorkNext, DeclaredMediaContentTypes, ForcedMMS, QueueState, MediaOrdinals`,
		"sms_callback_reports":   `RecordID, EnvironmentID, State, ` + function + `(Attempts) AS Attempts, Updated`,
		"email_callback_reports": `ID, RecordID, EnvironmentID, State, Attempts, ` + function + `(Updated) AS Updated`,
		"webhook_requests":       `Sort, ID, Method, Path, Query, ` + function + `(Headers) AS Headers, ` + function + `(Body) AS Body, BodySize, ContentType, SourceIP, Read, Created, Snippet, Authority, EscapedPath`,
	}
	for table, columns := range views {
		if _, err := database.Exec(`ALTER TABLE ` + table + ` RENAME TO ` + table + `_backing`); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`CREATE VIEW ` + table + ` AS SELECT ` + columns + ` FROM ` + table + `_backing`); err != nil {
			t.Fatal(err)
		}
	}
	type route struct{ name, kind, id, suffix string }
	routes := []route{
		{"email detail", "email", emailID, "/messages/" + emailID},
		{"raw email", "email", emailID, "/messages/" + emailID + "/raw?dl=1"},
		{"headers", "email", emailID, "/messages/" + emailID + "/headers"},
		{"attachment", "email", emailID, "/messages/" + emailID + "/part/" + message.Attachments[0].PartID},
		{"inline image preview", "email", emailID, "/messages/" + emailID + "/part/" + message.Inline[0].PartID + "/preview"},
		{"HTML check", "email", emailID, "/messages/" + emailID + "/html-check"},
		{"email addresses", "email", emailID, "/messages/" + emailID + "/links"},
		{"image alternatives", "email", emailID, "/messages/" + emailID + "/image-alternatives"},
		{"email simulation", "email", emailID, "/messages/" + emailID + "/simulation"},
		{"email callback activity", "email", emailID, "/messages/" + emailID + "/callback"},
		{"SMS detail", "sms", smsID, "/sms/" + smsID},
		{"SMS simulation", "sms", smsID, "/sms/" + smsID + "/simulation"},
		{"SMS callback report", "sms", smsID, "/sms/" + smsID + "/callback"},
		{"webhook detail", "webhook", hookID, "/webhooks/" + hookID},
		{"webhook body", "webhook", hookID, "/webhooks/" + hookID + "/body"},
		{"webhook JSON assertion", "webhook", hookID, "/webhooks/" + hookID + "/assert-json"},
		{"webhook header assertion", "webhook", hookID, "/webhooks/" + hookID + "/assert-header"},
	}
	router := apiRoutes()
	assertionBody := `{"pointer":"/marker","expected_json":"\"synthetic-marker\""}`
	requestForRoute := func(requestCtx context.Context, route route) *http.Request {
		method, body := http.MethodGet, ""
		if route.name == "webhook JSON assertion" {
			method, body = http.MethodPost, assertionBody
		} else if route.name == "webhook header assertion" {
			method, body = http.MethodPost, `{"name":"X-Trace"}`
		}
		return httptest.NewRequest(method, "/api/v1/environments/"+env+route.suffix, strings.NewReader(body)).WithContext(requestCtx)
	}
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
			{"ownership changed", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = ? AND RecordID = ?`, `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = ? AND RecordID = ?`, []any{otherEnv, route.kind, route.id}, []any{env, route.kind, route.id}, false},
		}
		for _, tc := range cases {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				request := func(requestCtx context.Context) *http.Request {
					if tc.service {
						requestCtx = websession.WithServicePrincipal(requestCtx, service)
					} else {
						requestCtx = websession.WithPrincipal(requestCtx, principal)
					}
					return requestForRoute(requestCtx, route)
				}
				before := httptest.NewRecorder()
				router.ServeHTTP(before, request(ctx))
				if before.Code != http.StatusOK {
					t.Fatalf("authorized read returned HTTP %d", before.Code)
				}
				if route.name == "SMS detail" && !strings.Contains(before.Body.String(), smsMediaURL) {
					t.Fatal("authorized SMS detail did not include the media URL")
				}
				if route.name == "email detail" && (!strings.Contains(before.Body.String(), privateBlindAddress) || !strings.Contains(before.Body.String(), `"AMPSource"`) || !strings.Contains(before.Body.String(), "amp-private-only")) {
					t.Fatal("authorized email detail did not include the blind recipient or AMP source")
				}
				arm()
				defer unblock()
				w := httptest.NewRecorder()
				done := make(chan struct{})
				go func() { router.ServeHTTP(w, request(ctx)); close(done) }()
				select {
				case <-entered:
				case <-done:
					t.Fatal("read completed before access changed")
				case <-time.After(5 * time.Second):
					t.Fatal("read did not reach the content gate")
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
					t.Fatal("read did not finish after access changed")
				}
				if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-marker") || strings.Contains(w.Body.String(), "media-sensitive-only") || strings.Contains(w.Body.String(), privateBlindAddress) || strings.Contains(w.Body.String(), "amp-private-only") || strings.Contains(w.Header().Get("Content-Disposition"), "synthetic-marker") {
					t.Errorf("read returned data after %s: HTTP %d", tc.name, w.Code)
				}
			})
		}
		t.Run(route.name+"/canceled", func(t *testing.T) {
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			requestCtx = websession.WithPrincipal(requestCtx, principal)
			r := requestForRoute(requestCtx, route)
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
				t.Fatal("read did not reach the content gate")
			}
			cancel()
			unblock()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("read did not finish after cancellation")
			}
			if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "synthetic-marker") || strings.Contains(w.Body.String(), privateBlindAddress) || strings.Contains(w.Body.String(), "amp-private-only") || strings.Contains(w.Header().Get("Content-Disposition"), "synthetic-marker") {
				t.Errorf("canceled read returned capture data: HTTP %d", w.Code)
			}
			if _, err := storage.GetProjectEnvironment(ctx, env); err != nil {
				t.Fatalf("database was not usable after cancellation: %v", err)
			}
		})
	}

	t.Run("email detail/unreadable after grant removal", func(t *testing.T) {
		if _, err := storage.SetMessageTags(emailID, []string{"SyntheticTag"}); err != nil {
			t.Fatal(err)
		}
		var tagID int
		if err := database.QueryRow(`SELECT ID FROM tags WHERE Name = 'SyntheticTag'`).Scan(&tagID); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`UPDATE tags SET Name = NULL WHERE ID = ?`, tagID); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := database.Exec(`UPDATE tags SET Name = 'SyntheticTag' WHERE ID = ?`, tagID); err != nil {
				t.Errorf("restore synthetic tag: %v", err)
			}
		}()
		request := func() *http.Request {
			requestCtx := websession.WithPrincipal(ctx, principal)
			return httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+"/messages/"+emailID, nil).WithContext(requestCtx)
		}
		before := httptest.NewRecorder()
		router.ServeHTTP(before, request())
		if before.Code != http.StatusInternalServerError {
			t.Fatalf("authorized unreadable record returned HTTP %d", before.Code)
		}
		arm()
		defer unblock()
		w := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { router.ServeHTTP(w, request()); close(done) }()
		select {
		case <-entered:
		case <-done:
			t.Fatal("read completed before access changed")
		case <-time.After(5 * time.Second):
			t.Fatal("read did not reach the content gate")
		}
		if _, err := database.Exec(`DELETE FROM project_memberships WHERE ProjectID = ? AND Issuer = ? AND Subject = ?`, project.ID, principal.Issuer, principal.Subject); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := database.Exec(`INSERT INTO project_memberships (ProjectID, Issuer, Subject, Role) VALUES (?, ?, ?, 'viewer')`, project.ID, principal.Issuer, principal.Subject); err != nil {
				t.Errorf("restore synthetic grant: %v", err)
			}
		}()
		unblock()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("unreadable read did not finish after access changed")
		}
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-marker") || strings.Contains(w.Body.String(), privateBlindAddress) {
			t.Errorf("unreadable record was revealed after grant removal: HTTP %d", w.Code)
		}
	})

	const adminUsername, adminPassword = "record-admin", "synthetic-admin-password"
	if err := storage.CreateLocalUser(ctx, adminUsername, adminPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE local_users SET Admin = 1 WHERE Username = ?`, adminUsername); err != nil {
		t.Fatal(err)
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
	type signOutRoute struct{ name, path, user, password string }
	signOutRoutes := make([]signOutRoute, 0, len(routes)+1)
	for _, route := range routes {
		signOutRoutes = append(signOutRoutes, signOutRoute{route.name, "/api/v1/environments/" + env + route.suffix, username, password})
	}
	signOutRoutes = append(signOutRoutes, signOutRoute{"standalone webhook body", "/api/v1/webhook/" + hookID + "/body", adminUsername, adminPassword})
	for index, route := range signOutRoutes {
		t.Run(route.name+"/sign-out", func(t *testing.T) {
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			dialer := &net.Dialer{Timeout: 5 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(fmt.Sprintf("127.0.0.%d", index+2))}}
			transport := &http.Transport{DialContext: dialer.DialContext}
			defer transport.CloseIdleConnections()
			client := &http.Client{Jar: jar, Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			form := url.Values{"username": {route.user}, "password": {route.password}}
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
				status      int
				body        string
				disposition string
				err         error
			}
			arm()
			defer unblock()
			done := make(chan result, 1)
			go func() {
				method, requestBody := http.MethodGet, ""
				if route.name == "webhook JSON assertion" {
					method, requestBody = http.MethodPost, assertionBody
				} else if route.name == "webhook header assertion" {
					method, requestBody = http.MethodPost, `{"name":"X-Trace"}`
				}
				request, err := http.NewRequest(method, app.URL+route.path, strings.NewReader(requestBody))
				if err != nil {
					done <- result{err: err}
					return
				}
				if method == http.MethodPost {
					request.Header.Set("Origin", app.URL)
					request.Header.Set("Content-Type", "application/json")
				}
				response, err := client.Do(request)
				if err != nil {
					done <- result{err: err}
					return
				}
				defer response.Body.Close()
				body, err := io.ReadAll(response.Body)
				done <- result{status: response.StatusCode, body: string(body), disposition: response.Header.Get("Content-Disposition"), err: err}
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
				if result.err != nil || result.status != http.StatusNotFound || strings.Contains(result.body, "synthetic-marker") || strings.Contains(result.body, privateBlindAddress) || strings.Contains(result.disposition, "synthetic-marker") {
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
