package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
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

func TestHTTPMockFixtureRoundTrip(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mock-fixtures.db"))
			config.TenantID, config.LocalAuth, config.OpenWorkspace = "", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic fixtures")
			if err != nil {
				t.Fatal(err)
			}
			var envs []string
			for _, name := range []string{"Source", "Destination"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				items, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(items) != 1 {
					t.Fatal("missing fixture environment")
				}
				envs = append(envs, items[0].ID)
			}
			var writers [2]storage.ServiceToken
			var secrets [2]string
			var viewer storage.ServiceToken
			if mode == "local" {
				for i, env := range envs {
					writers[i], secrets[i], err = storage.IssueServiceToken(ctx, env, "fixture writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
				viewer, _, err = storage.IssueServiceToken(ctx, envs[0], "fixture viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
			}
			router := apiRoutes()
			request := func(method, env, suffix, body string, token storage.ServiceToken) *httptest.ResponseRecorder {
				t.Helper()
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
			for _, input := range []string{
				`{"method":"POST","path":"/orders","status":202,"content_type":"application/json","body":"{\"state\":\"accepted\"}","headers":[{"name":"X-Fixture","value":"one"},{"name":"X-Fixture","value":"two"}]}`,
				`{"method":"GET","path":"/health","status":503,"content_type":"text/plain","body":"unavailable"}`,
			} {
				if w := request(http.MethodPost, envs[0], "", input, writers[0]); w.Code != http.StatusCreated {
					t.Fatalf("create fixture source returned %d", w.Code)
				}
			}
			reader := writers[0]
			if mode == "local" {
				reader = viewer
			}
			exported := request(http.MethodGet, envs[0], "/fixture", "", reader)
			if exported.Code != http.StatusOK || exported.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("fixture export returned %d", exported.Code)
			}
			var fixture struct {
				Version int                      `json:"version"`
				Rules   []map[string]interface{} `json:"rules"`
			}
			if json.Unmarshal(exported.Body.Bytes(), &fixture) != nil || fixture.Version != 1 || len(fixture.Rules) != 2 {
				t.Fatal("exported fixture has an unexpected format")
			}
			for _, rule := range fixture.Rules {
				if _, hasID := rule["id"]; hasID || rule["created_at"] != nil || rule["environment_id"] != nil {
					t.Fatal("export included source identity")
				}
			}
			imported := request(http.MethodPost, envs[1], "/fixture", exported.Body.String(), writers[1])
			if imported.Code != http.StatusCreated || !strings.Contains(imported.Body.String(), `"imported":2`) {
				t.Fatalf("fixture import returned %d", imported.Code)
			}
			second := request(http.MethodGet, envs[1], "/fixture", "", writers[1])
			var reexported struct {
				Version int                      `json:"version"`
				Rules   []map[string]interface{} `json:"rules"`
			}
			if second.Code != http.StatusOK || json.Unmarshal(second.Body.Bytes(), &reexported) != nil || !reflect.DeepEqual(fixture, reexported) {
				t.Fatal("exported fixture did not round-trip")
			}
			count := func() int {
				t.Helper()
				rules, err := storage.ListHTTPMockRules(ctx, envs[1])
				if err != nil {
					t.Fatal(err)
				}
				return len(rules)
			}
			conflicting := `{"version":1,"rules":[{"method":"GET","path":"/new-first","status":200,"content_type":"text/plain","body":"new"},{"method":"POST","path":"/orders","status":202,"content_type":"application/json","body":"duplicate"}]}`
			if w := request(http.MethodPost, envs[1], "/fixture", conflicting, writers[1]); w.Code != http.StatusConflict || count() != 2 {
				t.Fatal("conflicting import did not roll back the earlier rule")
			}
			invalid := []string{
				`{}`,
				`{"version":2,"rules":[]}`,
				`{"version":1,"version":1,"rules":[]}`,
				`{"version":1,"rules":null}`,
				`{"version":1,"rules":[null]}`,
				`{"version":1,"rules":[],"extra":true}`,
				`{"version":1,"rules":[]} {}`,
				`{"version":1,"rules":[{"method":"GET","method":"POST","path":"/x","status":200,"content_type":"text/plain","body":""}]}`,
				`{"version":1,"rules":[{"method":"GET","path":"/x","status":200,"content_type":"text/plain"}]}`,
				`{"version":1,"rules":[{"method":"GET","path":"/x","status":200,"content_type":"text/plain","body":null}]}`,
				`{"version":1,"rules":[{"method":"GET","path":"/x","status":200,"content_type":"text/plain","body":"\ud800"}]}`,
				`{"version":1,"rules":[{"method":"GET","path":"/x","status":200,"content_type":"text/plain","body":"` + string([]byte{0xff}) + `"}]}`,
				`{"version":1,"rules":[{"method":"GET","path":"/x","status":200,"content_type":"text/plain","body":"","headers":[{"name":"X-Test","name":"X-Other","value":"x"}]}]}`,
				`{"version":1,"rules":[{"method":"GET","path":"/x","status":200,"content_type":"text/plain","body":"","headers":[{"name":"Set-Cookie","value":"x=y; Domain=evil.test"}]}]}`,
			}
			tooMany := make([]map[string]any, 101)
			for i := range tooMany {
				tooMany[i] = map[string]any{"method": "GET", "path": fmt.Sprintf("/many-%d", i), "status": 200, "content_type": "text/plain", "body": ""}
			}
			tooManyJSON, _ := json.Marshal(map[string]any{"version": 1, "rules": tooMany})
			invalid = append(invalid, string(tooManyJSON), strings.Repeat(" ", 12<<20+1))
			for index, payload := range invalid {
				if w := request(http.MethodPost, envs[1], "/fixture", payload, writers[1]); w.Code != http.StatusBadRequest || count() != 2 {
					t.Fatalf("invalid fixture %d returned %d or changed rules", index, w.Code)
				}
			}
			if w := request(http.MethodPost, envs[1], "/fixture", `{"version":1,"rules":[]}`, writers[1]); w.Code != http.StatusCreated || count() != 2 {
				t.Fatal("empty exported fixture did not round-trip")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_fixture_rule BEFORE INSERT ON http_mock_rules WHEN NEW.Path = '/fail' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			failed := `{"version":1,"rules":[{"method":"GET","path":"/new-first","status":200,"content_type":"text/plain","body":"new"},{"method":"GET","path":"/fail","status":200,"content_type":"text/plain","body":"fail"}]}`
			if w := request(http.MethodPost, envs[1], "/fixture", failed, writers[1]); w.Code != http.StatusInternalServerError || count() != 2 {
				t.Fatal("failed import left partial rules")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_fixture_rule`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_fixture_writer AFTER INSERT ON http_mock_rules BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if w := request(http.MethodPost, envs[1], "/fixture", conflicting, writers[1]); w.Code != http.StatusNotFound || count() != 2 {
					t.Fatal("revoked writer learned a conflict or left partial rules")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_fixture_writer`); err != nil {
					t.Fatal(err)
				}
			}
			if w := request(http.MethodPost, envs[1], "/fixture", failed, writers[1]); w.Code != http.StatusCreated || count() != 4 {
				t.Fatal("fixture import did not recover after rollback")
			}
			r := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"fixture":"synthetic"}`))
			r.RemoteAddr = "127.0.0.1:1234"
			if mode == "open" {
				r.Header.Set("X-DevLab-Environment", envs[1])
			} else {
				r.Header.Set("Authorization", "Bearer "+secrets[1])
			}
			w := httptest.NewRecorder()
			webhookd.CaptureHandler(w, r)
			if w.Code != http.StatusAccepted || w.Body.String() != `{"state":"accepted"}` || len(w.Header().Values("X-Fixture")) != 2 {
				t.Fatal("imported fixture did not produce the same response")
			}
			if captures, err := storage.ListEnvironmentWebhooks(envs[1], 0, 10); err != nil || len(captures) != 1 {
				t.Fatal("fixture invocation was not captured in the destination environment")
			}
			if mode == "local" {
				if w := request(http.MethodPost, envs[0], "/fixture", exported.Body.String(), viewer); w.Code != http.StatusNotFound {
					t.Fatal("viewer imported fixture rules")
				}
				if w := request(http.MethodGet, envs[1], "/fixture", "", viewer); w.Code != http.StatusNotFound {
					t.Fatal("viewer exported another environment's rules")
				}
			}
			concurrent := `{"version":1,"rules":[{"method":"GET","path":"/concurrent","status":200,"content_type":"text/plain","body":"ok"}]}`
			results := make(chan int, 2)
			for i := 0; i < 2; i++ {
				go func() { results <- request(http.MethodPost, envs[1], "/fixture", concurrent, writers[1]).Code }()
			}
			first, secondStatus := <-results, <-results
			if !((first == http.StatusCreated && secondStatus == http.StatusConflict) || (first == http.StatusConflict && secondStatus == http.StatusCreated)) || count() != 5 {
				t.Fatalf("concurrent imports returned %d and %d or changed the wrong rules", first, secondStatus)
			}
			for i := count(); i < 99; i++ {
				body := fmt.Sprintf(`{"method":"GET","path":"/fill-%d","status":200,"content_type":"text/plain","body":""}`, i)
				if w := request(http.MethodPost, envs[1], "", body, writers[1]); w.Code != http.StatusCreated {
					t.Fatalf("could not prepare rule limit: %d", w.Code)
				}
			}
			limitFixture := `{"version":1,"rules":[{"method":"GET","path":"/limit-first","status":200,"content_type":"text/plain","body":""},{"method":"GET","path":"/limit-second","status":200,"content_type":"text/plain","body":""}]}`
			if w := request(http.MethodPost, envs[1], "/fixture", limitFixture, writers[1]); w.Code != http.StatusConflict || count() != 99 {
				t.Fatal("rule-limit conflict left a partially imported fixture")
			}
		})
	}
}

func TestHTTPMockFixtureFullExportRoundTrip(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "full-fixture.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", false, true
	setup()
	defer storage.Close()
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
	group, err := storage.CreateGroup(ctx, "Large synthetic fixtures")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"Source", "Destination"} {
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
	for i := 0; i < storage.MaxHTTPMockRules; i++ {
		rule := storage.HTTPMockRule{
			Method: http.MethodGet, Path: fmt.Sprintf("/%s%07d", strings.Repeat("<", 2040), i),
			Status: 200, ContentType: "text/plain", Body: strings.Repeat("<", 4096),
			Headers: []storage.HTTPMockHeader{
				{Name: "X-A", Value: strings.Repeat("<", 4093)},
				{Name: "X-B", Value: strings.Repeat("<", 4093)},
			},
		}
		if _, err := storage.CreateHTTPMockRule(ctx, envs[0], rule); err != nil {
			t.Fatalf("create near-limit rule %d: %v", i, err)
		}
	}
	router := apiRoutes()
	request := func(method, env string, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/environments/"+env+"/mock-rules/fixture", strings.NewReader(body)).WithContext(ctx)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	exported := request(http.MethodGet, envs[0], "")
	if exported.Code != http.StatusOK || exported.Body.Len() < 8<<20 || exported.Body.Len() > 12<<20 {
		t.Fatalf("near-limit export returned status %d and %d bytes", exported.Code, exported.Body.Len())
	}
	if imported := request(http.MethodPost, envs[1], exported.Body.String()); imported.Code != http.StatusCreated {
		t.Fatalf("near-limit export could not be imported: %d", imported.Code)
	}
	second := request(http.MethodGet, envs[1], "")
	if second.Code != http.StatusOK || second.Body.String() != exported.Body.String() {
		t.Fatal("near-limit fixture changed during the round trip")
	}
}

func TestHTTPMockFixtureCapacityAndRevocation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mock-fixture-capacity.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Fixture capacity")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("missing fixture environment")
	}
	env := envs[0].ID
	token, _, err := storage.IssueServiceToken(ctx, env, "fixture writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	principal := func(token storage.ServiceToken) websession.ServicePrincipal {
		return websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
	}
	payload := `{"version":1,"rules":[{"method":"GET","path":"/capacity","status":200,"content_type":"text/plain","body":"ok"}]}`
	var bodies []*pausedCaptureBody
	result := make(chan int, 2)
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			for _, body := range bodies {
				close(body.release)
			}
		})
	}
	defer release()
	for i := 0; i < 2; i++ {
		body := &pausedCaptureBody{reader: strings.NewReader(payload), entered: make(chan struct{}), release: make(chan struct{})}
		bodies = append(bodies, body)
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/mock-rules/fixture", body)
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), principal(token)))
		go func() { w := httptest.NewRecorder(); router.ServeHTTP(w, r); result <- w.Code }()
		select {
		case <-body.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("fixture request did not reach its body read")
		}
	}
	probe := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+"/mock-rules/fixture", nil)
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), principal(token)))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := probe(); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "1" {
		t.Fatal("fixture capacity did not return a retryable response")
	}
	if err := storage.RevokeServiceToken(ctx, env, token.ID); err != nil {
		t.Fatal(err)
	}
	if w := probe(); w.Code != http.StatusNotFound {
		t.Fatal("busy fixture disclosed status to a revoked credential")
	}
	release()
	for i := 0; i < 2; i++ {
		select {
		case status := <-result:
			if status != http.StatusNotFound {
				t.Fatalf("revoked fixture request returned %d", status)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("fixture request did not finish after release")
		}
	}
	if rules, err := storage.ListHTTPMockRules(ctx, env); err != nil || len(rules) != 0 {
		t.Fatal("revoked fixture request created rules")
	}
	fresh, _, err := storage.IssueServiceToken(ctx, env, "new writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+env+"/mock-rules/fixture", strings.NewReader(payload))
	r = r.WithContext(websession.WithServicePrincipal(r.Context(), principal(fresh)))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatal("fixture capacity did not recover")
	}
}
