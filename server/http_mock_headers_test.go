package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestHTTPMockResponseHeaders(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mock-headers.db"))
			config.TenantID, config.LocalAuth, config.OpenWorkspace = "", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic response headers")
			if err != nil {
				t.Fatal(err)
			}
			var envs []string
			for _, name := range []string{"First", "Second"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				environments, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(environments) != 1 {
					t.Fatal("missing synthetic environment")
				}
				envs = append(envs, environments[0].ID)
			}
			issue := func(env string, role access.Role) (storage.ServiceToken, string) {
				token, secret, err := storage.IssueServiceToken(ctx, env, "synthetic", role, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				return token, secret
			}
			var writer, viewer, other storage.ServiceToken
			var writerSecret, otherSecret string
			if mode == "local" {
				writer, writerSecret = issue(envs[0], access.Developer)
				viewer, _ = issue(envs[0], access.Viewer)
				other, otherSecret = issue(envs[1], access.Developer)
			}
			router := apiRoutes()
			request := func(method, env, suffix string, payload any, token storage.ServiceToken) *httptest.ResponseRecorder {
				t.Helper()
				var body string
				if raw, ok := payload.(string); ok {
					body = raw
				} else if payload != nil {
					data, err := json.Marshal(payload)
					if err != nil {
						t.Fatal(err)
					}
					body = string(data)
				}
				r := httptest.NewRequest(method, "/api/v1/environments/"+env+"/mock-rules"+suffix, strings.NewReader(body))
				if mode == "open" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}))
				} else {
					r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			headers := []map[string]string{{"name": "Retry-After", "value": "30"}, {"name": "X-Trace", "value": "first"}, {"name": "x-trace", "value": "second"}, {"name": "Location", "value": "/next"}, {"name": "X-Synthetic", "value": "<sample> مرحبا &"}}
			input := map[string]any{"method": "GET", "path": "/limited", "status": 429, "content_type": "text/plain", "body": "wait", "headers": headers}
			w := request(http.MethodPost, envs[0], "", input, writer)
			var created struct {
				Rule struct {
					ID      string              `json:"id"`
					Headers []map[string]string `json:"headers"`
				} `json:"rule"`
			}
			if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.Rule.ID == "" || !reflect.DeepEqual(created.Rule.Headers, headers) {
				t.Fatalf("header-bearing create = %d: %s", w.Code, w.Body.String())
			}
			if mode == "local" {
				if w := request(http.MethodPost, envs[0], "", input, viewer); w.Code != http.StatusNotFound {
					t.Fatalf("viewer write = %d", w.Code)
				}
				if w := request(http.MethodGet, envs[0], "", nil, other); w.Code != http.StatusNotFound {
					t.Fatalf("cross-environment read = %d", w.Code)
				}
				if w := request(http.MethodGet, envs[0], "", nil, viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Retry-After") {
					t.Fatal("viewer could not inspect headers")
				}
			}
			for _, name := range []string{"Content-Type", "content-length", "Transfer-Encoding", "Connection", "Trailer", "set-cookie2", "Strict-Transport-Security", "Clear-Site-Data", "Alt-Svc", "Access-Control-Allow-Origin", "X-MIM-DevLab-Mock", "Proxy-Authenticate", "Bad Name"} {
				bad := map[string]any{"method": "GET", "path": "/invalid", "status": 200, "content_type": "text/plain", "headers": []map[string]string{{"name": name, "value": "x"}}}
				if w := request(http.MethodPost, envs[0], "", bad, writer); w.Code != http.StatusBadRequest {
					t.Fatalf("reserved or invalid header %q = %d", name, w.Code)
				}
			}
			for _, cookie := range []string{"session=x; Domain=evil.test", "messagepit_session=x", "id=1; SameSite=None", "x"} {
				bad := map[string]any{"method": "GET", "path": "/invalid", "status": 200, "content_type": "text/plain", "headers": []map[string]string{{"name": "Set-Cookie", "value": cookie}}}
				if w := request(http.MethodPost, envs[0], "", bad, writer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid Set-Cookie %q = %d", cookie, w.Code)
				}
			}
			if w := request(http.MethodPost, envs[0], "", map[string]any{"method": "GET", "path": "/host-cookie", "status": 200, "content_type": "text/plain", "headers": []map[string]string{{"name": "Set-Cookie", "value": "session=x; Path=/"}}}, writer); w.Code != http.StatusCreated {
				t.Fatalf("host-only Set-Cookie = %d", w.Code)
			}
			for _, raw := range []string{
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":null}`,
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":[null]}`,
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":[{"name":"X-Test","name":"Set-Cookie","value":"x"}]}`,
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":[{"name":"X-Test","value":"x\r\nInjected: yes"}]}`,
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":[{"name":"X-Test","value":null}]}`,
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":[{"name":"X-Test","value":"x","extra":true}]}`,
				`{"method":"GET","path":"/invalid","status":200,"content_type":"text/plain","headers":[{"name":"X-Test","value":"\ud800"}]}`,
			} {
				if w := request(http.MethodPost, envs[0], "", raw, writer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid header JSON = %d", w.Code)
				}
			}
			many := make([]map[string]string, 33)
			for i := range many {
				many[i] = map[string]string{"name": "X-Test", "value": "x"}
			}
			tooMany := map[string]any{"method": "GET", "path": "/invalid", "status": 200, "content_type": "text/plain", "headers": many}
			if w := request(http.MethodPost, envs[0], "", tooMany, writer); w.Code != http.StatusBadRequest {
				t.Fatalf("too many headers = %d", w.Code)
			}
			validCount := map[string]any{"method": "GET", "path": "/valid-count", "status": 200, "content_type": "text/plain", "headers": many[:32]}
			if w := request(http.MethodPost, envs[0], "", validCount, writer); w.Code != http.StatusCreated {
				t.Fatalf("32 headers = %d", w.Code)
			}
			validSize := map[string]any{"method": "GET", "path": "/valid-size", "status": 200, "content_type": "text/plain", "headers": []map[string]string{{"name": "X-A", "value": strings.Repeat("a", 4096)}, {"name": "X-B", "value": strings.Repeat("b", 4090)}}}
			if w := request(http.MethodPost, envs[0], "", validSize, writer); w.Code != http.StatusCreated {
				t.Fatalf("8192 header bytes = %d", w.Code)
			}
			for _, invalid := range [][]map[string]string{
				{{"name": strings.Repeat("a", 129), "value": "x"}},
				{{"name": "X-Test", "value": strings.Repeat("x", 4097)}},
				{{"name": "X-A", "value": strings.Repeat("a", 4096)}, {"name": "X-B", "value": strings.Repeat("b", 4096)}},
			} {
				bad := map[string]any{"method": "GET", "path": "/invalid", "status": 200, "content_type": "text/plain", "headers": invalid}
				if w := request(http.MethodPost, envs[0], "", bad, writer); w.Code != http.StatusBadRequest {
					t.Fatalf("oversized headers = %d", w.Code)
				}
			}
			server := httptest.NewTLSServer(http.HandlerFunc(webhookd.CaptureHandler))
			defer server.Close()
			invoke := func(env, secret string) *http.Response {
				t.Helper()
				r, err := http.NewRequest(http.MethodGet, server.URL+"/limited", nil)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", env)
				} else {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				response, err := server.Client().Do(r)
				if err != nil {
					t.Fatal(err)
				}
				return response
			}
			verify := func() {
				t.Helper()
				response := invoke(envs[0], writerSecret)
				defer response.Body.Close()
				body, err := io.ReadAll(response.Body)
				if err != nil || response.StatusCode != 429 || string(body) != "wait" || response.Header.Get("Retry-After") != "30" || response.Header.Get("Location") != "/next" || response.Header.Get("X-Synthetic") != "<sample> مرحبا &" || !reflect.DeepEqual(response.Header.Values("X-Trace"), []string{"first", "second"}) || response.Header.Get("X-MIM-DevLab-Mock") != "matched" || !strings.Contains(strings.ToLower(response.Header.Get("Access-Control-Expose-Headers")), "retry-after") {
					t.Fatal("configured headers were not served correctly over TLS")
				}
			}
			verify()
			response := invoke(envs[1], otherSecret)
			if response.StatusCode != http.StatusOK || response.Header.Get("Retry-After") != "" || response.Header.Get("X-MIM-DevLab-Mock") != "" {
				t.Fatal("another environment received configured headers")
			}
			response.Body.Close()
			before := map[string]any{"method": "GET", "path": "/limited", "status": 429, "content_type": "text/plain", "body": "wait", "headers": headers}
			after := map[string]any{"method": "GET", "path": "/limited", "status": 429, "content_type": "text/plain", "body": "wait", "headers": []map[string]string{{"name": "Retry-After", "value": "60"}}}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_header_update BEFORE UPDATE ON http_mock_rules BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request(http.MethodPut, envs[0], "/"+created.Rule.ID, map[string]any{"rule": after, "expected": before}, writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("failed header edit = %d", w.Code)
			}
			if _, err := db.Exec(`DROP TRIGGER fail_header_update`); err != nil {
				t.Fatal(err)
			}
			verify()
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_during_header_update AFTER UPDATE ON http_mock_rules BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if w := request(http.MethodPut, envs[0], "/"+created.Rule.ID, map[string]any{"rule": after, "expected": before}, writer); w.Code != http.StatusNotFound {
					t.Fatalf("revoked header edit = %d", w.Code)
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_during_header_update`); err != nil {
					t.Fatal(err)
				}
				verify()
			}
			if w := request(http.MethodPut, envs[0], "/"+created.Rule.ID, map[string]any{"rule": after, "expected": before}, writer); w.Code != http.StatusOK {
				t.Fatalf("header edit = %d", w.Code)
			}
			oldExpected := map[string]any{"method": "GET", "path": "/limited", "status": 429, "content_type": "text/plain", "body": "wait"}
			if w := request(http.MethodPut, envs[0], "/"+created.Rule.ID, map[string]any{"rule": oldExpected, "expected": oldExpected}, writer); w.Code != http.StatusConflict {
				t.Fatalf("old client overwrote headers: %d", w.Code)
			}
			response = invoke(envs[0], writerSecret)
			if response.StatusCode != 429 || response.Header.Get("Retry-After") != "60" {
				t.Fatal("updated header was lost")
			}
			response.Body.Close()
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			response = invoke(envs[0], writerSecret)
			if response.Header.Get("Retry-After") != "60" {
				t.Fatal("headers did not survive restart")
			}
			response.Body.Close()
			for _, corrupt := range []string{`[{"name":"X-Test","name":"Set-Cookie","value":"x"}]`, `[{"name":"Set-Cookie","value":"session=x; Domain=evil.test"}]`, `[{"name":"Set-Cookie","value":"messagepit_session=x"}]`, `null`} {
				if _, err := db.Exec(`UPDATE http_mock_rules SET Headers = ? WHERE ID = ?`, corrupt, created.Rule.ID); err != nil {
					t.Fatal(err)
				}
				if w := request(http.MethodGet, envs[0], "", nil, writer); w.Code != http.StatusInternalServerError {
					t.Fatalf("corrupt headers listed: %d", w.Code)
				}
				capturesBefore, err := storage.ListEnvironmentWebhooks(envs[0], 0, 100)
				if err != nil {
					t.Fatal(err)
				}
				response = invoke(envs[0], writerSecret)
				if response.StatusCode != http.StatusInternalServerError || response.Header.Get("X-MIM-DevLab-Mock") != "" || response.Header.Get("Set-Cookie") != "" {
					t.Fatal("corrupt headers were served")
				}
				response.Body.Close()
				capturesAfter, err := storage.ListEnvironmentWebhooks(envs[0], 0, 100)
				if err != nil || len(capturesAfter) != len(capturesBefore) {
					t.Fatal("corrupt rule left a captured request")
				}
			}
			if _, err := db.Exec(`UPDATE http_mock_rules SET Headers = ? WHERE ID = ?`, `[{"name":"Retry-After","value":"60"}]`, created.Rule.ID); err != nil {
				t.Fatal(err)
			}
			response = invoke(envs[0], writerSecret)
			if response.StatusCode != 429 || response.Header.Get("Retry-After") != "60" {
				t.Fatal("repair did not restore the response")
			}
			response.Body.Close()
		})
	}
}
