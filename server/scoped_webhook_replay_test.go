package server

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

var webhookReplayGateNumber atomic.Uint64

func TestScopedWebhookReplay(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
			oldLocal, oldOpen, oldWAL, oldPolicy := config.LocalAuth, config.OpenWorkspace, config.DisableWAL, config.ScopedWebhookReplayPolicyFile
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
				config.LocalAuth, config.OpenWorkspace, config.DisableWAL, config.ScopedWebhookReplayPolicyFile = oldLocal, oldOpen, oldWAL, oldPolicy
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-replay.db"))
			config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", mode == "local", mode == "open"
			config.DisableWAL = false
			var function string
			var entered, release chan struct{}
			var armed atomic.Bool
			var gateTimedOut atomic.Bool
			if mode == "local" {
				entered, release = make(chan struct{}, 1), make(chan struct{}, 1)
				function = fmt.Sprintf("webhook_replay_gate_%d", webhookReplayGateNumber.Add(1))
				if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
					if armed.CompareAndSwap(true, false) {
						entered <- struct{}{}
						select {
						case <-release:
						case <-time.After(8 * time.Second):
							gateTimedOut.Store(true)
							return nil, fmt.Errorf("synthetic replay gate timed out")
						}
					}
					return args[0], nil
				}); err != nil {
					t.Fatal(err)
				}
				defer func() {
					select {
					case release <- struct{}{}:
					default:
					}
				}()
			}
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic webhook replay")
			if err != nil {
				t.Fatal(err)
			}
			var envs, projects []string
			for _, name := range []string{"First", "Other"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				projects = append(projects, project.ID)
				environments, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(environments) != 1 {
					t.Fatal("missing synthetic environment")
				}
				envs = append(envs, environments[0].ID)
			}
			var writer, viewer storage.ServiceToken
			var writerSecret string
			var developer websession.Principal
			if mode == "local" {
				writer, writerSecret, err = storage.IssueServiceToken(ctx, envs[0], "writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				const username, password = "replay-developer", "synthetic-replay-password"
				if err := storage.CreateLocalUser(ctx, username, password); err != nil {
					t.Fatal(err)
				}
				developer, err = storage.AuthenticateLocalUser(ctx, username, password)
				if err != nil {
					t.Fatal(err)
				}
				if err := storage.AddGroupMember(ctx, group.ID, developer.Issuer, developer.Subject); err != nil {
					t.Fatal(err)
				}
				if err := storage.GrantProjectRole(ctx, projects[0], developer.Issuer, developer.Subject, access.Developer); err != nil {
					t.Fatal(err)
				}
				viewer, _, err = storage.IssueServiceToken(ctx, envs[0], "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
			}
			type received struct {
				method, path, contentType, authority string
				body                                 []byte
				headers                              http.Header
			}
			receivedRequests := make(chan received, 4)
			var receiver *httptest.Server
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				receivedRequests <- received{r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type"), r.Host, body, r.Header.Clone()}
				if r.URL.Path == "/redirect" {
					w.Header().Set("Location", receiver.URL+"/not-approved")
					w.WriteHeader(http.StatusTemporaryRedirect)
					return
				}
				w.Header().Set("X-Private-Response", "response-secret")
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, "response-secret")
			})
			if os.Getenv("DEVLAB_REPLAY_TLS_CHILD") == "1" {
				receiver = httptest.NewTLSServer(handler)
			} else {
				receiver = httptest.NewServer(handler)
			}
			defer receiver.Close()
			destination := receiver.URL + "/receive?case=synthetic"
			redirect := receiver.URL + "/redirect"
			policy := map[string]any{"targets": []any{
				map[string]any{"environment_id": envs[0], "url": destination, "allowed_ips": []string{"127.0.0.1/32"}},
				map[string]any{"environment_id": envs[0], "url": redirect, "allowed_ips": []string{"127.0.0.1/32"}},
			}}
			encoded, _ := json.Marshal(policy)
			config.ScopedWebhookReplayPolicyFile = filepath.Join(t.TempDir(), "policy.json")
			if err := os.WriteFile(config.ScopedWebhookReplayPolicyFile, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			binary := []byte{0xff, 0x00, 0x80, 'o', 'k'}
			headers := map[string][]string{
				"Content-Type": {"multipart/form-data; boundary=synthetic"}, "X-Signature": {"test-signature"},
				"Authorization": {"Bearer private"}, "Cookie": {"private"}, "Proxy-Authorization": {"private"},
				"Connection": {"X-Remove"}, "X-Remove": {"hop-by-hop"},
			}
			id, err := storage.StoreWebhookInEnvironment(ctx, envs[0], "POST", "/original", "private=query", headers, binary, "multipart/form-data", "")
			if err != nil {
				t.Fatal(err)
			}
			foreign, err := storage.StoreWebhookInEnvironment(ctx, envs[1], "POST", "/other", "", nil, []byte("foreign body"), "text/plain", "")
			if err != nil {
				t.Fatal(err)
			}
			empty, err := storage.StoreWebhookInEnvironment(ctx, envs[0], "GET", "/empty", "", nil, nil, "text/plain", "")
			if err != nil {
				t.Fatal(err)
			}
			getWithBody, err := storage.StoreWebhookInEnvironment(ctx, envs[0], "GET", "/get-with-body", "", nil, binary, "application/octet-stream", "")
			if err != nil {
				t.Fatal(err)
			}
			connect, err := storage.StoreWebhookInEnvironment(ctx, envs[0], "CONNECT", "/tunnel", "", nil, nil, "", "")
			if err != nil {
				t.Fatal(err)
			}
			router := apiRoutes()
			request := func(env, record, body string, principal storage.ServiceToken) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/webhooks/"+record+"/replay", strings.NewReader(body))
				if mode == "open" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}))
				} else {
					r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: principal.ID, EnvironmentID: principal.EnvironmentID, Role: principal.Role}))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			body := func(url string, include bool) string {
				value, _ := json.Marshal(map[string]any{"url": url, "include_headers": include})
				return string(value)
			}
			capturing := httptest.NewRequest(http.MethodPost, "/capture-entry%2Fsegment?original=private", bytes.NewReader(binary))
			capturing.RemoteAddr = "127.0.0.1:1234"
			capturing.Host = "original.example.test:8443"
			capturing.Header.Set("Content-Type", "multipart/form-data; boundary=synthetic")
			capturing.Header.Set("X-Signature", "capture-signature")
			capturing.Header.Set("Cookie", "private")
			if mode == "local" {
				capturing.Header.Set("Authorization", "Bearer "+writerSecret)
			} else {
				capturing.Header.Set("X-DevLab-Environment", envs[0])
			}
			captured := httptest.NewRecorder()
			webhookd.CaptureHandler(captured, capturing)
			if captured.Code != http.StatusOK {
				t.Fatalf("capture listener returned %d", captured.Code)
			}
			items, err := storage.ListEnvironmentWebhooks(envs[0], 0, 20)
			if err != nil {
				t.Fatal(err)
			}
			capturedID := ""
			for _, item := range items {
				if item.Path == "/capture-entry/segment" {
					capturedID = item.ID
				}
			}
			if capturedID == "" {
				t.Fatal("captured request was not found in its environment")
			}
			capturedTarget, err := storage.GetWebhook(capturedID)
			if err != nil || capturedTarget.Authority != "original.example.test:8443" || capturedTarget.EscapedPath != "/capture-entry%2Fsegment" {
				t.Fatal("captured request target was not retained")
			}
			for _, environment := range envs {
				r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environment+"/webhooks/"+capturedID, nil)
				if mode == "open" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}))
				} else {
					r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role}))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				if environment == envs[0] {
					var detail storage.WebhookRequest
					if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.Authority != capturedTarget.Authority || detail.EscapedPath != capturedTarget.EscapedPath {
						t.Fatalf("scoped target detail returned %d", w.Code)
					}
				} else if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), capturedTarget.Authority) {
					t.Fatal("another environment exposed the captured target")
				}
			}
			if w := request(envs[0], capturedID, body(destination, true), writer); w.Code != http.StatusOK {
				t.Fatalf("captured request replay returned %d", w.Code)
			}
			if got := <-receivedRequests; !bytes.Equal(got.body, binary) || got.path != "/receive?case=synthetic" || got.authority != receiver.Listener.Addr().String() || got.contentType != "multipart/form-data; boundary=synthetic" || got.headers.Get("X-Signature") != "capture-signature" || got.headers.Get("Authorization") != "" || got.headers.Get("Cookie") != "" {
				t.Fatal("capture-to-replay changed the request or forwarded credentials")
			}
			for _, include := range []bool{false, true} {
				w := request(envs[0], id, body(destination, include), writer)
				var result struct {
					Status int `json:"status"`
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Status != http.StatusAccepted || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "response-secret") {
					t.Fatalf("replay returned HTTP %d or exposed receiver data", w.Code)
				}
				select {
				case got := <-receivedRequests:
					if got.method != "POST" || got.path != "/receive?case=synthetic" || got.contentType != "multipart/form-data; boundary=synthetic" || !bytes.Equal(got.body, binary) || got.headers.Get("X-Mim-Devlab-Replay") != "true" {
						t.Fatal("receiver did not get the original method and bytes at the approved URL")
					}
					if (got.headers.Get("X-Signature") != "") != include || got.headers.Get("Authorization") != "" || got.headers.Get("Cookie") != "" || got.headers.Get("Proxy-Authorization") != "" || got.headers.Get("X-Remove") != "" {
						t.Fatal("replay forwarded incorrect captured headers")
					}
				case <-time.After(3 * time.Second):
					t.Fatal("approved receiver was not called")
				}
			}
			if w := request(envs[0], empty, body(destination, false), writer); w.Code != http.StatusOK {
				t.Fatalf("empty GET replay returned HTTP %d", w.Code)
			}
			select {
			case got := <-receivedRequests:
				if got.method != "GET" || len(got.body) != 0 || got.contentType != "text/plain" {
					t.Fatal("empty GET replay changed the request")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("empty GET did not reach the receiver")
			}
			if w := request(envs[0], getWithBody, body(destination, false), writer); w.Code != http.StatusOK {
				t.Fatalf("GET with body returned HTTP %d", w.Code)
			}
			if got := <-receivedRequests; got.method != "GET" || !bytes.Equal(got.body, binary) {
				t.Fatal("GET replay did not preserve the captured bytes")
			}
			if w := request(envs[0], id, body(redirect, false), writer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":307`) {
				t.Fatal("redirect response was not reported")
			}
			if got := <-receivedRequests; got.path != "/redirect" {
				t.Fatal("replay reached an unexpected destination")
			}
			database := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			defer database.Close()
			if _, err := database.Exec(`UPDATE webhook_requests SET BodySize = 999 WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			if w := request(envs[0], id, body(destination, false), writer); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("corrupt body returned %d", w.Code)
			}
			if _, err := database.Exec(`UPDATE webhook_requests SET BodySize = ? WHERE ID = ?`, len(binary), id); err != nil {
				t.Fatal(err)
			}
			if _, err := database.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, strings.Repeat(" ", storage.MaxWebhookReplayHeaderBytes+1), id); err != nil {
				t.Fatal(err)
			}
			if w := request(envs[0], id, body(destination, false), writer); w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized headers returned %d", w.Code)
			}
			headerJSON, _ := json.Marshal(headers)
			if _, err := database.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, string(headerJSON), id); err != nil {
				t.Fatal(err)
			}
			policyPath := config.ScopedWebhookReplayPolicyFile
			config.ScopedWebhookReplayPolicyFile = ""
			if w := request(envs[0], id, body(destination, false), writer); w.Code != http.StatusServiceUnavailable {
				t.Fatalf("disabled policy returned %d", w.Code)
			}
			config.ScopedWebhookReplayPolicyFile = policyPath
			if w := request(envs[0], id, body(destination, false), writer); w.Code != http.StatusOK {
				t.Fatalf("replay did not recover: %d", w.Code)
			}
			<-receivedRequests
			for _, tc := range []struct {
				env, record, body string
				principal         storage.ServiceToken
				status            int
			}{
				{envs[0], foreign, body(destination, false), writer, http.StatusNotFound},
				{envs[1], id, body(destination, false), writer, http.StatusNotFound},
				{envs[0], "latest", body(destination, false), writer, http.StatusNotFound},
				{envs[0], connect, body(destination, false), writer, http.StatusUnprocessableEntity},
				{envs[0], id, body(receiver.URL+"/unapproved", false), writer, http.StatusForbidden},
				{envs[0], id, `{"url":"a","url":"b"}`, writer, http.StatusBadRequest},
			} {
				if w := request(tc.env, tc.record, tc.body, tc.principal); w.Code != tc.status {
					t.Fatalf("denied replay returned %d, want %d", w.Code, tc.status)
				}
			}
			if mode == "local" {
				userRequest := func() *httptest.ResponseRecorder {
					r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+envs[0]+"/webhooks/"+id+"/replay", strings.NewReader(body(destination, false)))
					r = r.WithContext(websession.WithPrincipal(r.Context(), developer))
					w := httptest.NewRecorder()
					router.ServeHTTP(w, r)
					return w
				}
				if w := userRequest(); w.Code != http.StatusOK {
					t.Fatalf("local developer replay returned %d", w.Code)
				}
				<-receivedRequests
				if err := storage.RevokeProjectRole(ctx, projects[0], developer.Issuer, developer.Subject); err != nil {
					t.Fatal(err)
				}
				if w := userRequest(); w.Code != http.StatusNotFound {
					t.Fatalf("removed project grant returned %d", w.Code)
				}
				if w := request(envs[0], id, body(destination, false), viewer); w.Code != http.StatusNotFound {
					t.Fatal("viewer could replay a captured request")
				}
				if _, err := database.Exec(`ALTER TABLE webhook_requests RENAME TO webhook_requests_backing`); err != nil {
					t.Fatal(err)
				}
				view := `CREATE VIEW webhook_requests AS SELECT Sort, ID, Method, Path, Query, Headers, ` + function + `(Body) AS Body, BodySize, ContentType, SourceIP, Read, Created, Snippet, Authority, EscapedPath FROM webhook_requests_backing`
				if _, err := database.Exec(view); err != nil {
					t.Fatal(err)
				}
				armed.Store(true)
				result := make(chan *httptest.ResponseRecorder, 1)
				go func() { result <- request(envs[0], id, body(destination, false), writer) }()
				select {
				case <-entered:
				case <-time.After(4 * time.Second):
					t.Fatal("replay did not pause while reading")
				}
				if _, err := database.Exec(`UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, writer.ID); err != nil {
					t.Fatal(err)
				}
				release <- struct{}{}
				select {
				case w := <-result:
					if w.Code != http.StatusNotFound {
						t.Fatalf("revoked in-flight replay returned %d", w.Code)
					}
				case <-time.After(4 * time.Second):
					t.Fatal("replay did not resume")
				}
				if gateTimedOut.Load() {
					t.Fatal("replay gate timed out before revocation")
				}
				if w := request(envs[0], id, body(destination, false), writer); w.Code != http.StatusNotFound {
					t.Fatal("revoked token could replay a captured request")
				}
				if _, err := database.Exec(`UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, writer.ID); err != nil {
					t.Fatal(err)
				}
				if w := request(envs[0], id, body(destination, false), writer); w.Code != http.StatusOK {
					t.Fatalf("replay did not recover after restoring access: %d", w.Code)
				}
				<-receivedRequests
			}
			select {
			case <-receivedRequests:
				t.Fatal("denied replay reached the receiver")
			default:
			}
		})
	}
}

func TestScopedWebhookReplayTrustedTLS(t *testing.T) {
	if os.Getenv("DEVLAB_REPLAY_TLS_CHILD") == "1" {
		return
	}
	server := httptest.NewTLSServer(http.NotFoundHandler())
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	server.Close()
	path := filepath.Join(t.TempDir(), "synthetic-ca.pem")
	if err := os.WriteFile(path, certificate, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestScopedWebhookReplay$", "-test.count=1")
	command.Env = append(os.Environ(), "DEVLAB_REPLAY_TLS_CHILD=1", "SSL_CERT_FILE="+path, "SSL_CERT_DIR="+t.TempDir())
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("trusted local TLS replay failed: %v\n%s", err, output)
	}
}
