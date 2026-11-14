package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEmailImageAlternativeInspection(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldRoot, oldLocal, oldOpen, oldMax
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "image-alternatives.db"))
			config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			var requests atomic.Int32
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); w.WriteHeader(http.StatusNoContent) }))
			defer receiver.Close()
			environment, other := storage.LegacyEnvironmentID, ""
			var principal websession.Principal
			if mode == "local" {
				if err := storage.CreateLocalUser(ctx, "reader", "synthetic-test-password"); err != nil {
					t.Fatal(err)
				}
				var err error
				principal, err = storage.AuthenticateLocalUser(ctx, "reader", "synthetic-test-password")
				if err != nil {
					t.Fatal(err)
				}
			} else if mode == "open" {
				principal = websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}
			}
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Image text inspection")
				if err != nil {
					t.Fatal(err)
				}
				if mode == "local" {
					if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
						t.Fatal(err)
					}
				}
				for i, name := range []string{"First", "Second"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					if mode == "local" {
						if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Viewer); err != nil {
							t.Fatal(err)
						}
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatalf("environment: %v", err)
					}
					if i == 0 {
						environment = envs[0].ID
					} else {
						other = envs[0].ID
					}
				}
			}
			store := func(html string) string {
				t.Helper()
				raw := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + html)
				id, err := storage.StoreInEnvironment(ctx, environment, &raw, nil)
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			source := fmt.Sprintf(`<p>Report</p><img src="%s/private?secret=synthetic"><img alt=""><IMG ALT="Chart"><script>var text = '<img>'</script><!-- <img> -->`, receiver.URL)
			id := store(source)
			router := apiRoutes()
			path := func(environment, id string) string {
				if mode == "standalone" {
					return "/api/v1/message/" + id + "/image-alternatives"
				}
				return "/api/v1/environments/" + environment + "/messages/" + id + "/image-alternatives"
			}
			request := func(path string, actor websession.Principal) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, path, nil)
				if mode != "standalone" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), actor))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			result := struct {
				Images     int   `json:"images"`
				MissingAlt []int `json:"missing_alt"`
				EmptyAlt   []int `json:"empty_alt"`
				Truncated  bool  `json:"truncated"`
			}{}
			w := request(path(environment, id), principal)
			if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Images != 3 || !reflect.DeepEqual(result.MissingAlt, []int{1}) || !reflect.DeepEqual(result.EmptyAlt, []int{2}) || result.Truncated || strings.Contains(w.Body.String(), "synthetic") {
				t.Fatalf("%s inspection returned %d: %s", mode, w.Code, w.Body.String())
			}
			if requests.Load() != 0 {
				t.Fatal("inspection contacted an image URL")
			}
			large := store(strings.Repeat("x", 1<<20) + "<img>")
			w = request(path(environment, large), principal)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.Truncated || result.Images != 0 || len(result.MissingAlt) != 0 {
				t.Fatalf("oversized HTML was not reported as incomplete: %d", w.Code)
			}
			many := store(strings.Repeat("<img>", 201))
			w = request(path(environment, many), principal)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.Truncated || result.Images != 200 || len(result.MissingAlt) != 200 {
				t.Fatalf("excess images were not reported as incomplete: %d", w.Code)
			}
			if mode == "standalone" {
				if w := request(path(environment, "latest"), principal); w.Code != http.StatusOK {
					t.Fatalf("standalone latest inspection = %d", w.Code)
				}
			}
			if mode != "standalone" {
				if w := request(path(other, id), principal); w.Code != http.StatusNotFound {
					t.Fatalf("cross-environment read = %d", w.Code)
				}
			}
			if mode == "local" {
				if err := storage.CreateLocalUser(ctx, "outsider", "synthetic-test-password"); err != nil {
					t.Fatal(err)
				}
				outsider, err := storage.AuthenticateLocalUser(ctx, "outsider", "synthetic-test-password")
				if err != nil {
					t.Fatal(err)
				}
				if w := request(path(environment, id), outsider); w.Code != http.StatusNotFound {
					t.Fatalf("ungranted inspection = %d", w.Code)
				}
			}
			if w := request(path(environment, "missing"), principal); w.Code != http.StatusNotFound {
				t.Fatalf("missing inspection = %d", w.Code)
			}
			if w := request(path(environment, id), principal); w.Code != http.StatusOK {
				t.Fatalf("inspection did not recover after denial: %d", w.Code)
			}
		})
	}
}
