package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedEmailTags(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "tags.db"))
			config.TenantID, config.LocalAuth, config.OpenWorkspace = "", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic tags")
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
					t.Fatal("missing environment")
				}
				environments = append(environments, envs[0].ID)
			}
			var writer, viewer, other storage.ServiceToken
			if mode == "local" {
				issue := func(env string, role access.Role) storage.ServiceToken {
					token, _, err := storage.IssueServiceToken(ctx, env, "synthetic", role, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					return token
				}
				writer, viewer, other = issue(environments[0], access.Developer), issue(environments[0], access.Viewer), issue(environments[1], access.Developer)
			}
			body := []byte("From: synthetic@example.test\r\nTo: test@example.test\r\nSubject: Tags\r\n\r\nBody")
			first, err := storage.StoreInEnvironment(ctx, environments[0], &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			second, err := storage.StoreInEnvironment(ctx, environments[0], &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			foreign, err := storage.StoreInEnvironment(ctx, environments[1], &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			router := apiRoutes()
			request := func(method, env, suffix, payload string, token storage.ServiceToken) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, "/api/v1/environments/"+env+suffix, strings.NewReader(payload))
				if mode == "open" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}))
				} else {
					r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			tagPath := func(id string) string { return "/messages/" + id + "/tags" }
			payload := func(tag string) string { data, _ := json.Marshal(map[string]string{"tag": tag}); return string(data) }
			checkTags := func(w *httptest.ResponseRecorder, expected []string) {
				t.Helper()
				var result struct {
					Tags []string `json:"tags"`
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !reflect.DeepEqual(result.Tags, expected) {
					t.Fatalf("tag response = %d or tag values differ", w.Code)
				}
			}
			tag := "  مرحبا / <tag>  "
			checkTags(request("POST", environments[0], tagPath(first), payload(tag), writer), []string{tag})
			checkTags(request("POST", environments[0], tagPath(first), payload(tag), writer), []string{tag})
			checkTags(request("POST", environments[0], tagPath(second), payload(tag), writer), []string{tag})
			checkTags(request("POST", environments[1], tagPath(foreign), payload(tag), other), []string{tag})
			if mode == "local" {
				for _, token := range []storage.ServiceToken{viewer, other} {
					if w := request("POST", environments[0], tagPath(first), payload("denied"), token); w.Code != http.StatusNotFound {
						t.Fatalf("unauthorized add = %d", w.Code)
					}
				}
				if w := request("GET", environments[0], "/messages-by-tag?tag="+url.QueryEscape(tag), "", viewer); w.Code != http.StatusOK {
					t.Fatalf("viewer read = %d", w.Code)
				}
			}
			legacyRequest := httptest.NewRequest("PUT", "/api/v1/tags", strings.NewReader(`{"IDs":["`+first+`"],"Tags":["legacy overwrite"]}`))
			legacyRequest = legacyRequest.WithContext(websession.WithPrincipal(legacyRequest.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}))
			legacyResponse := httptest.NewRecorder()
			router.ServeHTTP(legacyResponse, legacyRequest)
			if legacyResponse.Code != http.StatusNotFound {
				t.Fatalf("legacy bulk change crossed scope: %d", legacyResponse.Code)
			}
			if w := request("POST", environments[0], tagPath(foreign), payload("denied"), writer); w.Code != http.StatusNotFound {
				t.Fatalf("foreign record = %d", w.Code)
			}
			if w := request("POST", environments[0], tagPath("latest"), payload("denied"), writer); w.Code != http.StatusNotFound {
				t.Fatalf("latest shortcut = %d", w.Code)
			}
			for _, invalid := range []string{`{}`, `{"tag":null}`, `{"tag":"a","tag":"b"}`, `{"tag":"a","unknown":1}`, `{"tag":"\ud800"}`, `{"tag":""}`, `{"tag":"   "}`, payload("\n"), payload(strings.Repeat("x", 1001))} {
				if w := request("POST", environments[0], tagPath(first), invalid, writer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid tag = %d", w.Code)
				}
			}
			long := strings.Repeat("ش", 1000)
			checkTags(request("POST", environments[0], tagPath(first), payload(long), writer), []string{tag, long})
			filter := "/messages-by-tag?tag=" + url.QueryEscape(tag) + "&limit=1"
			w := request("GET", environments[0], filter, "", writer)
			var page struct {
				Messages []struct{ ID string }
				Total    int
				Next     string `json:"next_cursor"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Total != 2 || page.Next == "" {
				t.Fatalf("filtered page = %d, count = %d, total = %d", w.Code, len(page.Messages), page.Total)
			}
			w = request("GET", environments[0], filter+"&cursor="+url.QueryEscape(page.Next), "", writer)
			var next struct {
				Messages []struct{ ID string }
				Total    int
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &next) != nil || len(next.Messages) != 1 || next.Total != 2 || next.Messages[0].ID == page.Messages[0].ID {
				t.Fatal("filtered continuation failed")
			}
			if w = request("GET", environments[1], "/messages-by-tag?tag="+url.QueryEscape(tag)+"&limit=10", "", other); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &next) != nil || len(next.Messages) != 1 || next.Messages[0].ID != foreign {
				t.Fatal("filtered results crossed environments")
			}
			if w = request("GET", environments[0], "/messages-by-tag?tag="+url.QueryEscape(long)+"&cursor="+url.QueryEscape(page.Next), "", writer); w.Code != http.StatusBadRequest {
				t.Fatalf("cursor reused for different tag = %d", w.Code)
			}
			checkTags(request("DELETE", environments[0], tagPath(first), payload(tag), writer), []string{long})
			checkTags(request("DELETE", environments[0], tagPath(first), payload(tag), writer), []string{long})
			checkTags(request("POST", environments[0], tagPath(first), payload("Case"), writer), []string{"Case", long})
			checkTags(request("POST", environments[0], tagPath(first), payload("case"), writer), []string{"Case", "case", long})
			checkTags(request("DELETE", environments[0], tagPath(first), payload("Case"), writer), []string{"case", long})
			checkTags(request("DELETE", environments[0], tagPath(first), payload("case"), writer), []string{long})
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_tag_insert BEFORE INSERT ON message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request("POST", environments[0], tagPath(first), payload("will roll back"), writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("failed write = %d", w.Code)
			}
			if _, err := db.Exec(`DROP TRIGGER fail_tag_insert`); err != nil {
				t.Fatal(err)
			}
			checkTags(request("POST", environments[0], tagPath(first), payload("recovered"), writer), []string{"recovered", long})
			if _, err := db.Exec(`CREATE TRIGGER fail_tag_cleanup BEFORE DELETE ON tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request("DELETE", environments[0], tagPath(first), payload("recovered"), writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("failed removal = %d", w.Code)
			}
			if _, err := db.Exec(`DROP TRIGGER fail_tag_cleanup`); err != nil {
				t.Fatal(err)
			}
			checkTags(request("POST", environments[0], tagPath(first), payload("recovered"), writer), []string{"recovered", long})
			limitRecord, err := storage.StoreInEnvironment(ctx, environments[0], &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 20; i++ {
				if w := request("POST", environments[0], tagPath(limitRecord), payload(fmt.Sprintf("tag-%02d", i)), writer); w.Code != http.StatusOK {
					t.Fatalf("add within limit = %d", w.Code)
				}
			}
			if w := request("POST", environments[0], tagPath(limitRecord), payload("too many"), writer); w.Code != http.StatusConflict {
				t.Fatalf("tag limit = %d", w.Code)
			}
			if w := request("POST", environments[0], tagPath(limitRecord), payload("tag-00"), writer); w.Code != http.StatusOK {
				t.Fatalf("idempotence at limit = %d", w.Code)
			}
			if w := request("DELETE", environments[0], tagPath(limitRecord), payload("tag-00"), writer); w.Code != http.StatusOK {
				t.Fatalf("remove at limit = %d", w.Code)
			}
			byteLimitRecord, err := storage.StoreInEnvironment(ctx, environments[0], &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, symbol := range []string{"😀", "😁", "😂", "😃"} {
				if w := request("POST", environments[0], tagPath(byteLimitRecord), payload(strings.Repeat(symbol, 1000)), writer); w.Code != http.StatusOK {
					t.Fatalf("add at byte limit = %d", w.Code)
				}
			}
			if w := request("POST", environments[0], tagPath(byteLimitRecord), payload("a"), writer); w.Code != http.StatusConflict {
				t.Fatalf("byte limit = %d", w.Code)
			}
			concurrent, err := storage.StoreInEnvironment(ctx, environments[0], &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			responses := make(chan int, 8)
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					responses <- request("POST", environments[0], tagPath(concurrent), payload(fmt.Sprintf("parallel-%d", i)), writer).Code
				}(i)
			}
			wg.Wait()
			close(responses)
			for code := range responses {
				if code != http.StatusOK {
					t.Fatalf("concurrent add = %d", code)
				}
			}
			concurrentMessage, err := storage.ReadMessageContext(ctx, concurrent)
			if err != nil || len(concurrentMessage.Tags) != 8 {
				t.Fatal("concurrent tags were lost")
			}
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_tag_writer AFTER INSERT ON message_tags BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if w := request("POST", environments[0], tagPath(first), payload("revoked"), writer); w.Code != http.StatusNotFound {
					t.Fatalf("revoked write = %d", w.Code)
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_tag_writer`); err != nil {
					t.Fatal(err)
				}
				checkTags(request("POST", environments[0], tagPath(first), payload("after revocation rollback"), writer), []string{"after revocation rollback", "recovered", long})
			}
		})
	}
}
