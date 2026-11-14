package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestAMPSourceDetailsAndScope(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldRoot, oldLocal, oldOpen, oldMax
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "amp-source.db"))
			config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			const amp = `<html><script>syntheticOnly()</script><img src="https://example.test/no-request"></html>`
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nFallback\r\n--B\r\nContent-Type: text/x-amp-html; charset=utf-8\r\n\r\n" + amp + "\r\n--B--\r\n")
			environment, other := storage.LegacyEnvironmentID, ""
			principal := websession.Principal{Issuer: "https://identity.example.test", Subject: "reader"}
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "AMP source test")
				if err != nil {
					t.Fatal(err)
				}
				if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 2; i++ {
					project, err := storage.CreateProject(ctx, group.ID, []string{"One", "Two"}[i])
					if err != nil {
						t.Fatal(err)
					}
					if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Viewer); err != nil {
						t.Fatal(err)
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
				if mode == "open" {
					principal = websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}
				}
			}
			id, err := storage.StoreInEnvironment(ctx, environment, &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			router := apiRoutes()
			request := func(path string, identity websession.Principal) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, path, nil)
				if mode != "standalone" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), identity))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			path := "/api/v1/message/" + id
			if mode != "standalone" {
				path = "/api/v1/environments/" + environment + "/messages/" + id
			}
			w := request(path, principal)
			var detail struct {
				AMPSource            *string
				AMPSourceUnavailable bool
				Text, HTML           string
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.AMPSource == nil || *detail.AMPSource != amp || detail.AMPSourceUnavailable || detail.Text != "Fallback" || detail.HTML != "" {
				t.Fatalf("%s detail status %d did not preserve AMP and fallback", mode, w.Code)
			}
			if mode != "standalone" {
				w = request("/api/v1/environments/"+other+"/messages/"+id, principal)
				if w.Code != http.StatusNotFound {
					t.Fatalf("cross-environment AMP source returned %d", w.Code)
				}
			}
			if mode == "local" {
				w = request(path, websession.Principal{Issuer: principal.Issuer, Subject: "ungranted"})
				if w.Code != http.StatusNotFound {
					t.Fatalf("ungranted AMP source returned %d", w.Code)
				}
			}
		})
	}
}
