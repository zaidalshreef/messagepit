package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestHTTPMockEditing(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mock-edit.db"))
			config.TenantID, config.LocalAuth, config.OpenWorkspace = "", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic editing")
			if err != nil {
				t.Fatal(err)
			}
			var environments []string
			for _, name := range []string{"First", "Second"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				envs, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(envs) != 1 {
					t.Fatal("missing synthetic environment")
				}
				environments = append(environments, envs[0].ID)
			}
			issue := func(env string, role access.Role) (storage.ServiceToken, string) {
				token, secret, err := storage.IssueServiceToken(ctx, env, "synthetic", role, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				return token, secret
			}
			var writer, viewer, other storage.ServiceToken
			var secret string
			if mode == "local" {
				writer, secret = issue(environments[0], access.Developer)
				viewer, _ = issue(environments[0], access.Viewer)
				other, _ = issue(environments[1], access.Developer)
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
			ruleInput := func(method, path string, status int, body string) map[string]any {
				return map[string]any{"method": method, "path": path, "status": status, "content_type": "text/plain", "body": body}
			}
			create := func(input map[string]any) storage.HTTPMockRule {
				w := request(http.MethodPost, environments[0], "", input, writer)
				var response struct {
					Rule storage.HTTPMockRule `json:"rule"`
				}
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Rule.ID == "" {
					t.Fatalf("create returned %d", w.Code)
				}
				return response.Rule
			}
			original := ruleInput("POST", "/initial", 503, "original")
			created := create(original)
			create(ruleInput("GET", "/occupied", 200, "occupied"))
			updated := map[string]any{"rule": ruleInput("PUT", "/changed", 202, "updated مرحبا"), "expected": original}
			if mode == "local" {
				if w := request(http.MethodPut, environments[0], "/"+created.ID, updated, viewer); w.Code != http.StatusNotFound {
					t.Fatalf("viewer edit = %d", w.Code)
				}
				if w := request(http.MethodPut, environments[0], "/"+created.ID, updated, other); w.Code != http.StatusNotFound {
					t.Fatalf("cross-environment edit = %d", w.Code)
				}
			}
			if w := request(http.MethodPut, environments[1], "/"+created.ID, updated, other); w.Code != http.StatusNotFound {
				t.Fatalf("guessed rule edit = %d", w.Code)
			}
			if w := request(http.MethodPut, environments[0], "/missing-rule", updated, writer); w.Code != http.StatusNotFound {
				t.Fatalf("missing rule edit = %d", w.Code)
			}
			w := request(http.MethodPut, environments[0], "/"+created.ID, updated, writer)
			var result struct {
				Rule storage.HTTPMockRule `json:"rule"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Rule.ID != created.ID || !result.Rule.Created.Equal(created.Created) || result.Rule.Path != "/changed" || result.Rule.Body != "updated مرحبا" {
				t.Fatalf("edit = %d: %s", w.Code, w.Body.String())
			}
			unchanged := ruleInput("PUT", "/changed", 202, "updated مرحبا")
			for i := 0; i < 2; i++ {
				if w := request(http.MethodPut, environments[0], "/"+created.ID, map[string]any{"rule": unchanged, "expected": unchanged}, writer); w.Code != http.StatusOK {
					t.Fatalf("unchanged edit = %d", w.Code)
				}
			}
			if w := request(http.MethodPut, environments[0], "/"+created.ID, updated, writer); w.Code != http.StatusConflict {
				t.Fatalf("stale edit = %d", w.Code)
			}
			conflict := map[string]any{"rule": ruleInput("GET", "/occupied", 201, "conflict"), "expected": ruleInput("PUT", "/changed", 202, "updated مرحبا")}
			if w := request(http.MethodPut, environments[0], "/"+created.ID, conflict, writer); w.Code != http.StatusConflict {
				t.Fatalf("duplicate edit = %d", w.Code)
			}
			for _, invalid := range []string{
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x"}}`,
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x"},"expected":{"method":"PUT","method":"GET","path":"/changed","status":202,"content_type":"text/plain","body":"updated"}}`,
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x"},"expected":null}`,
				`{"rule":null,"expected":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x"}}`,
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x"},"expected":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain"}}`,
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x"},"expected":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":null}}`,
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"x","unknown":true},"expected":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":""}}`,
				`{"rule":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":"\ud800"},"expected":{"method":"PUT","path":"/changed","status":202,"content_type":"text/plain","body":""}}`,
			} {
				if w := request(http.MethodPut, environments[0], "/"+created.ID, invalid, writer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid edit = %d", w.Code)
				}
			}
			invoke := func(method, path string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environments[0])
				} else {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				w := httptest.NewRecorder()
				webhookd.CaptureHandler(w, r)
				return w
			}
			if w := invoke("POST", "/initial"); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Mock") != "" {
				t.Fatal("old match remained active")
			}
			if w := invoke("PUT", "/changed"); w.Code != http.StatusAccepted || w.Body.String() != "updated مرحبا" {
				t.Fatal("new match or body missing")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_during_mock_update AFTER UPDATE ON http_mock_rules BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				revoked := map[string]any{"rule": ruleInput("PUT", "/changed", 201, "must roll back"), "expected": ruleInput("PUT", "/changed", 202, "updated مرحبا")}
				if w := request(http.MethodPut, environments[0], "/"+created.ID, revoked, writer); w.Code != http.StatusNotFound {
					t.Fatalf("in-transaction revocation = %d", w.Code)
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_during_mock_update`); err != nil {
					t.Fatal(err)
				}
				if w := invoke("PUT", "/changed"); w.Code != http.StatusAccepted || w.Body.String() != "updated مرحبا" {
					t.Fatal("revoked update did not roll back rule and credential")
				}
			}
			if _, err := db.Exec(`CREATE TRIGGER fail_mock_update BEFORE UPDATE ON http_mock_rules BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			retry := map[string]any{"rule": ruleInput("PUT", "/changed", 201, "recovered"), "expected": ruleInput("PUT", "/changed", 202, "updated مرحبا")}
			if w := request(http.MethodPut, environments[0], "/"+created.ID, retry, writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("failed edit = %d", w.Code)
			}
			if w := invoke("PUT", "/changed"); w.Code != http.StatusAccepted || w.Body.String() != "updated مرحبا" {
				t.Fatal("failed edit changed the rule")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_mock_update`); err != nil {
				t.Fatal(err)
			}
			if w := request(http.MethodPut, environments[0], "/"+created.ID, retry, writer); w.Code != http.StatusOK {
				t.Fatalf("retry = %d", w.Code)
			}
			if w := invoke("PUT", "/changed"); w.Code != http.StatusCreated || w.Body.String() != "recovered" {
				t.Fatal("retried edit not served")
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			if w := invoke("PUT", "/changed"); w.Code != http.StatusCreated || w.Body.String() != "recovered" {
				t.Fatal("edited rule did not survive database restart")
			}
			concurrent := func(body string) map[string]any {
				return map[string]any{"rule": ruleInput("PUT", "/changed", 200, body), "expected": ruleInput("PUT", "/changed", 201, "recovered")}
			}
			var wg sync.WaitGroup
			statuses := make(chan int, 2)
			for _, body := range []string{"first", "second"} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					statuses <- request(http.MethodPut, environments[0], "/"+created.ID, concurrent(body), writer).Code
				}()
			}
			wg.Wait()
			close(statuses)
			counts := map[int]int{}
			for status := range statuses {
				counts[status]++
			}
			if counts[http.StatusOK] != 1 || counts[http.StatusConflict] != 1 {
				t.Fatalf("concurrent edits: %v", counts)
			}
			if w := invoke("PUT", "/changed"); w.Code != http.StatusOK || (w.Body.String() != "first" && w.Body.String() != "second") {
				t.Fatalf("concurrent result = %d %q", w.Code, w.Body.String())
			}
			parallel := create(ruleInput("GET", "/parallel", 201, "version-a"))
			start := make(chan struct{})
			failures := make(chan error, 2)
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				previous := ruleInput("GET", "/parallel", 201, "version-a")
				for i := 0; i < 20; i++ {
					next := ruleInput("GET", "/parallel", 202, "version-b")
					if i%2 != 0 {
						next = ruleInput("GET", "/parallel", 201, "version-a")
					}
					w := request(http.MethodPut, environments[0], "/"+parallel.ID, map[string]any{"rule": next, "expected": previous}, writer)
					if w.Code != http.StatusOK {
						failures <- fmt.Errorf("concurrent update returned %d", w.Code)
						return
					}
					previous = next
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				for i := 0; i < 80; i++ {
					w := invoke("GET", "/parallel")
					if w.Header().Get("X-MIM-DevLab-Mock") != "matched" || !((w.Code == 201 && w.Body.String() == "version-a") || (w.Code == 202 && w.Body.String() == "version-b")) {
						failures <- fmt.Errorf("concurrent capture returned %d %q", w.Code, w.Body.String())
						return
					}
				}
			}()
			close(start)
			wg.Wait()
			close(failures)
			for err := range failures {
				t.Error(err)
			}
		})
	}
}

func TestHTTPMockEditRechecksAccessAfterBodyRead(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldWAL := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = oldDB, oldTenant, oldLocal, oldOpen, oldWAL
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mock-edit-inflight.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = "", true, false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic edit access")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("missing test environment")
	}
	env := envs[0].ID
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := apiRoutes()
	for _, scenario := range []string{"role revoked", "account disabled", "password reset", "token revoked", "token expired", "token downgraded", "active user", "active token"} {
		t.Run(scenario, func(t *testing.T) {
			user := strings.ReplaceAll(scenario, " ", "-")
			if err := storage.CreateLocalUser(ctx, user, "synthetic-test-password"); err != nil {
				t.Fatal(err)
			}
			principal, err := storage.AuthenticateLocalUser(ctx, user, "synthetic-test-password")
			if err != nil {
				t.Fatal(err)
			}
			if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
				t.Fatal(err)
			}
			if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Developer); err != nil {
				t.Fatal(err)
			}
			token, _, err := storage.IssueServiceToken(ctx, env, "synthetic", access.Developer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			actor := websession.WithPrincipal(ctx, principal)
			if strings.Contains(scenario, "token") {
				actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: env, Role: token.Role})
			}
			original := storage.HTTPMockRule{Method: "POST", Path: "/" + user, Status: 200, ContentType: "text/plain", Body: "before"}
			rule, err := storage.CreateHTTPMockRule(actor, env, original)
			if err != nil {
				t.Fatal(err)
			}
			input := map[string]any{"rule": map[string]any{"method": original.Method, "path": original.Path, "status": 201, "content_type": original.ContentType, "body": "after"}, "expected": map[string]any{"method": original.Method, "path": original.Path, "status": original.Status, "content_type": original.ContentType, "body": original.Body}}
			data, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			body := &pausedCaptureBody{reader: strings.NewReader(string(data)), entered: make(chan struct{}), release: make(chan struct{})}
			req := httptest.NewRequest(http.MethodPut, "/api/v1/environments/"+env+"/mock-rules/"+rule.ID, body).WithContext(actor)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { w := httptest.NewRecorder(); router.ServeHTTP(w, req); result <- w }()
			select {
			case <-body.entered:
			case <-time.After(5 * time.Second):
				close(body.release)
				t.Fatal("edit did not reach body read")
			}
			switch scenario {
			case "role revoked":
				err = storage.RevokeProjectRole(ctx, project.ID, principal.Issuer, principal.Subject)
			case "account disabled":
				err = storage.DisableLocalUser(ctx, user)
			case "password reset":
				err = storage.ResetLocalPassword(ctx, user, "synthetic-replacement-password")
			case "token revoked":
				err = storage.RevokeServiceToken(ctx, env, token.ID)
			case "token expired":
				_, err = db.ExecContext(ctx, `UPDATE service_tokens SET Expires = 0 WHERE ID = ?`, token.ID)
			case "token downgraded":
				_, err = db.ExecContext(ctx, `UPDATE service_tokens SET Role = ? WHERE ID = ?`, string(access.Viewer), token.ID)
			}
			close(body.release)
			if err != nil {
				t.Fatal(err)
			}
			var response *httptest.ResponseRecorder
			select {
			case response = <-result:
			case <-time.After(5 * time.Second):
				t.Fatal("edit did not finish")
			}
			want, bodyValue := http.StatusNotFound, "before"
			if strings.HasPrefix(scenario, "active") {
				want, bodyValue = http.StatusOK, "after"
			}
			if response.Code != want {
				t.Fatalf("status = %d, want %d", response.Code, want)
			}
			rules, err := storage.ListHTTPMockRules(ctx, env)
			if err != nil {
				t.Fatal(err)
			}
			for _, current := range rules {
				if current.ID == rule.ID && current.Body == bodyValue {
					return
				}
			}
			t.Fatal("rule changed without authorization or active edit was lost")
		})
	}
}
