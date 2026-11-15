package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestSMSQueueSettings(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot, oldOpen, oldLocal := config.Database, config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth = oldDB, oldTenant, oldRoot, oldOpen, oldLocal
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "queue-settings.db"))
			config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth = "", "/", mode == "open", mode == "local"
			setup()
			defer storage.Close()
			ctx := context.Background()
			admin := websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}
			var projectAdmin websession.Principal
			if mode == "local" {
				if err := storage.BootstrapLocalAdmin(ctx, "admin", "synthetic-admin-password"); err != nil {
					t.Fatal(err)
				}
				var err error
				admin, err = storage.AuthenticateLocalUser(ctx, "admin", "synthetic-admin-password")
				if err != nil {
					t.Fatal(err)
				}
				if err := storage.CreateLocalUser(ctx, "project-admin", "synthetic-user-password"); err != nil {
					t.Fatal(err)
				}
				projectAdmin, err = storage.AuthenticateLocalUser(ctx, "project-admin", "synthetic-user-password")
				if err != nil {
					t.Fatal(err)
				}
			}
			group, err := storage.CreateGroup(ctx, "Synthetic queue settings")
			if err != nil {
				t.Fatal(err)
			}
			var envs []string
			for _, name := range []string{"One", "Two"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "local" && len(envs) == 0 {
					if err := storage.AddGroupMember(ctx, group.ID, projectAdmin.Issuer, projectAdmin.Subject); err != nil {
						t.Fatal(err)
					}
					if err := storage.GrantProjectRole(ctx, project.ID, projectAdmin.Issuer, projectAdmin.Subject, access.Admin); err != nil {
						t.Fatal(err)
					}
				}
				environments, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(environments) != 1 {
					t.Fatal("environment unavailable")
				}
				envs = append(envs, environments[0].ID)
			}
			router := apiRoutes()
			request := func(method, env, body string, principal websession.Principal) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, "/api/v1/environments/"+env+"/sms-queue-settings", strings.NewReader(body))
				r = r.WithContext(websession.WithPrincipal(r.Context(), principal))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			type response struct {
				Revision string `json:"revision"`
				Hold     int    `json:"hold_seconds"`
				Validity int    `json:"default_validity_seconds"`
			}
			read := func(env string) response {
				t.Helper()
				w := request(http.MethodGet, env, "", admin)
				var got response
				if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Revision == "" {
					t.Fatalf("settings read: %d", w.Code)
				}
				return got
			}
			if got := read(envs[0]); got.Revision != "0" || got.Hold != 0 || got.Validity != 0 {
				t.Fatal("incorrect default")
			}
			if mode == "local" && request(http.MethodGet, envs[0], "", projectAdmin).Code != http.StatusForbidden {
				t.Fatal("project administrator read workspace settings")
			}
			body := `{"revision":"0","hold_seconds":4,"default_validity_seconds":2}`
			w := request(http.MethodPut, envs[0], body, admin)
			var saved response
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &saved) != nil || saved.Revision == "" || saved.Revision == "0" || saved.Hold != 4 || saved.Validity != 2 {
				t.Fatalf("settings save: %d", w.Code)
			}
			if request(http.MethodPut, envs[0], body, admin).Code != http.StatusConflict {
				t.Fatal("stale revision was accepted")
			}
			if got := read(envs[1]); got.Revision != "0" || got.Hold != 0 || got.Validity != 0 {
				t.Fatal("settings crossed environments")
			}
			for _, invalid := range []string{`{"revision":"x","hold_seconds":4}`, `{"revision":"x","hold_seconds":4,"default_validity_seconds":null}`, `{"revision":"x","hold_seconds":-1,"default_validity_seconds":0}`, `{"revision":"x","hold_seconds":0,"default_validity_seconds":36001}`, `{"revision":"x","hold_seconds":1.5,"default_validity_seconds":0}`, `{"revision":"x","Hold_seconds":4,"default_validity_seconds":0}`, `{"revision":"x","hold_seconds":0,"hold_seconds":1,"default_validity_seconds":0}`} {
				if request(http.MethodPut, envs[0], invalid, admin).Code != http.StatusBadRequest {
					t.Fatal("invalid setting accepted")
				}
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			if got := read(envs[0]); got != saved {
				t.Fatal("settings did not persist after reopen")
			}
			database, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			key := "ManagedSMSQueueSettingsV1:" + envs[0]
			if _, err := database.Exec(`UPDATE settings SET Value = 'invalid' WHERE Key = ?`, key); err != nil {
				t.Fatal(err)
			}
			if response := request(http.MethodGet, envs[0], "", admin); response.Code != http.StatusServiceUnavailable {
				t.Fatal("corrupt setting did not fail closed")
			}
			if _, err := database.Exec(`DELETE FROM project_environments WHERE ID = ?`, envs[0]); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := database.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, key).Scan(&count); err != nil || count != 0 {
				t.Fatal("environment deletion retained settings")
			}
		})
	}
}
