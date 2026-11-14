package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestManagedWebhookReplaySettings(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
			oldLocal, oldOpen, oldPolicy := config.LocalAuth, config.OpenWorkspace, config.ScopedWebhookReplayPolicyFile
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
				config.LocalAuth, config.OpenWorkspace, config.ScopedWebhookReplayPolicyFile = oldLocal, oldOpen, oldPolicy
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "replay-settings.db"))
			config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.ScopedWebhookReplayPolicyFile = "", "/", mode == "local", mode == "open", ""
			setup()
			defer storage.Close()
			ctx := context.Background()
			admin := websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}
			var developer websession.Principal
			if mode == "local" {
				if err := storage.BootstrapLocalAdmin(ctx, "admin", "synthetic-admin-password"); err != nil {
					t.Fatal(err)
				}
				var err error
				admin, err = storage.AuthenticateLocalUser(ctx, "admin", "synthetic-admin-password")
				if err != nil {
					t.Fatal(err)
				}
				if err := storage.CreateLocalUser(ctx, "developer", "synthetic-developer-password"); err != nil {
					t.Fatal(err)
				}
				developer, err = storage.AuthenticateLocalUser(ctx, "developer", "synthetic-developer-password")
				if err != nil {
					t.Fatal(err)
				}
			}
			group, err := storage.CreateGroup(ctx, "Replay settings")
			if err != nil {
				t.Fatal(err)
			}
			var envs, projects []string
			for _, name := range []string{"First", "Second"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				projects = append(projects, project.ID)
				if mode == "local" && len(envs) == 0 {
					if err := storage.AddGroupMember(ctx, group.ID, developer.Issuer, developer.Subject); err != nil {
						t.Fatal(err)
					}
					if err := storage.GrantProjectRole(ctx, project.ID, developer.Issuer, developer.Subject, access.Developer); err != nil {
						t.Fatal(err)
					}
				}
				environments, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(environments) != 1 {
					t.Fatal("missing environment")
				}
				envs = append(envs, environments[0].ID)
			}
			received := make(chan []byte, 3)
			waiting, release := make(chan struct{}, 1), make(chan struct{}, 1)
			var hold atomic.Bool
			defer func() {
				select {
				case release <- struct{}{}:
				default:
				}
			}()
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				received <- body
				if hold.CompareAndSwap(true, false) {
					waiting <- struct{}{}
					select {
					case <-release:
					case <-time.After(5 * time.Second):
						return
					}
				}
				w.WriteHeader(http.StatusAccepted)
			}))
			defer receiver.Close()
			target := receiver.URL + "/hook?token=synthetic-private-query"
			router := apiRoutes()
			request := func(method, path, payload string, principal websession.Principal, origin string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, strings.NewReader(payload))
				r = r.WithContext(websession.WithPrincipal(r.Context(), principal))
				if origin != "" {
					r.Header.Set("Origin", origin)
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			settingsPath := "/api/v1/environments/" + envs[0] + "/webhook-replay-settings"
			get := func(path string) (string, int) {
				t.Helper()
				w := request(http.MethodGet, path, "", admin, "")
				var data struct {
					Mode, Revision string
					Targets        []struct {
						URL        string   `json:"url"`
						AllowedIPs []string `json:"allowed_ips"`
					}
				}
				if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &data) != nil {
					t.Fatalf("settings read returned %d", w.Code)
				}
				if data.Mode != "managed" {
					t.Fatalf("unexpected settings mode %q", data.Mode)
				}
				return data.Revision, len(data.Targets)
			}
			revision, count := get(settingsPath)
			if revision != "0" || count != 0 {
				t.Fatal("new environment did not start empty")
			}
			payload := func(revision, target, ip string) string {
				encoded, _ := json.Marshal(map[string]any{"revision": revision, "targets": []any{map[string]any{"url": target, "allowed_ips": []string{ip}}}})
				return string(encoded)
			}
			if mode == "open" {
				if w := request(http.MethodPut, settingsPath, payload(revision, target, "127.0.0.1/32"), admin, "https://other.example.test"); w.Code != http.StatusForbidden {
					t.Fatal("cross-origin settings change was accepted")
				}
			} else {
				if w := request(http.MethodGet, settingsPath, "", developer, ""); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "synthetic-private-query") {
					t.Fatal("developer could inspect administrator receiver settings")
				}
			}
			if w := request(http.MethodPut, settingsPath, payload(revision, target, "invalid"), admin, ""); w.Code != http.StatusBadRequest {
				t.Fatalf("invalid CIDR returned %d", w.Code)
			}
			if w := request(http.MethodPut, settingsPath, `{"revision":"0","targets":[],"targets":[]}`, admin, ""); w.Code != http.StatusBadRequest {
				t.Fatalf("duplicate fields returned %d", w.Code)
			}
			if w := request(http.MethodPut, settingsPath, `{"revision":"0","REVISION":"0","targets":[]}`, admin, ""); w.Code != http.StatusBadRequest {
				t.Fatalf("ambiguous case-variant fields returned %d", w.Code)
			}
			if w := request(http.MethodPut, settingsPath, payload(revision, target, "127.0.0.1/32"), admin, ""); w.Code != http.StatusOK {
				t.Fatalf("settings save returned %d", w.Code)
			}
			if w := request(http.MethodPut, settingsPath, `{"revision":"0","targets":[]}`, admin, ""); w.Code != http.StatusConflict {
				t.Fatalf("stale settings returned %d", w.Code)
			}
			current, count := get(settingsPath)
			if current == revision || count != 1 {
				t.Fatal("approved receiver was not saved")
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			if afterRestart, count := get(settingsPath); afterRestart != current || count != 1 {
				t.Fatal("receiver settings did not survive reopening the database")
			}
			database := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			defer database.Close()
			if _, err := database.Exec(`CREATE TRIGGER synthetic_replay_settings_failure BEFORE UPDATE ON settings WHEN NEW.Key LIKE 'ManagedWebhookReplayPolicyV1:%' BEGIN SELECT RAISE(ABORT, 'private-storage-marker'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request(http.MethodPut, settingsPath, payload(current, receiver.URL+"/replacement", "127.0.0.1/32"), admin, ""); w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "private-storage-marker") {
				t.Fatal("storage failure was not reported safely")
			}
			if afterFailure, count := get(settingsPath); afterFailure != current || count != 1 {
				t.Fatal("failed settings update changed the saved policy")
			}
			if _, err := database.Exec(`DROP TRIGGER synthetic_replay_settings_failure`); err != nil {
				t.Fatal(err)
			}
			alternate := receiver.URL + "/replacement"
			if w := request(http.MethodPut, settingsPath, payload(current, alternate, "127.0.0.1/32"), admin, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/replacement") {
				t.Fatalf("receiver edit returned %d or did not replace the URL", w.Code)
			}
			editedRevision, _ := get(settingsPath)
			if w := request(http.MethodPut, settingsPath, payload(editedRevision, target, "127.0.0.1/32"), admin, ""); w.Code != http.StatusOK {
				t.Fatalf("receiver edit recovery returned %d", w.Code)
			}
			current, _ = get(settingsPath)
			if mode == "local" {
				if err := storage.GrantProjectRole(ctx, projects[0], developer.Issuer, developer.Subject, access.Admin); err != nil {
					t.Fatal(err)
				}
				if w := request(http.MethodGet, settingsPath, "", developer, ""); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "synthetic-private-query") {
					t.Fatal("project administrator could inspect workspace receiver settings")
				}
				token, _, err := storage.IssueServiceToken(ctx, envs[0], "synthetic developer token", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(http.MethodGet, settingsPath, nil)
				r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-private-query") {
					t.Fatal("service token could inspect workspace receiver settings")
				}
			}
			otherPath := "/api/v1/environments/" + envs[1] + "/webhook-replay-settings"
			if _, count := get(otherPath); count != 0 {
				t.Fatal("receiver settings crossed environments")
			}
			captured, err := storage.StoreWebhookInEnvironment(ctx, envs[0], "POST", "/original", "", nil, []byte("synthetic payload"), "text/plain", "")
			if err != nil {
				t.Fatal(err)
			}
			replayPath := "/api/v1/environments/" + envs[0] + "/webhooks/" + captured + "/replay"
			replay, _ := json.Marshal(map[string]any{"url": target})
			if w := request(http.MethodPost, replayPath, string(replay), admin, ""); w.Code != http.StatusOK {
				t.Fatalf("managed receiver replay returned %d", w.Code)
			}
			select {
			case got := <-received:
				if !bytes.Equal(got, []byte("synthetic payload")) {
					t.Fatal("receiver got the wrong payload")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("receiver was not called")
			}
			hold.Store(true)
			inFlight := make(chan *httptest.ResponseRecorder, 1)
			go func() { inFlight <- request(http.MethodPost, replayPath, string(replay), admin, "") }()
			select {
			case <-waiting:
			case <-time.After(4 * time.Second):
				t.Fatal("replay did not reach the receiver")
			}
			<-received
			if w := request(http.MethodPut, settingsPath, `{"revision":"`+current+`","targets":[]}`, admin, ""); w.Code != http.StatusOK {
				t.Fatalf("receiver removal returned %d", w.Code)
			}
			release <- struct{}{}
			select {
			case w := <-inFlight:
				if w.Code != http.StatusForbidden {
					t.Fatalf("in-flight replay returned %d after removal", w.Code)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("replay did not finish")
			}
			if w := request(http.MethodPost, replayPath, string(replay), admin, ""); w.Code != http.StatusForbidden {
				t.Fatalf("removed receiver returned %d", w.Code)
			}
			emptyRevision, _ := get(settingsPath)
			if w := request(http.MethodPut, settingsPath, payload(emptyRevision, target, "127.0.0.1/32"), admin, ""); w.Code != http.StatusOK {
				t.Fatalf("receiver restore returned %d", w.Code)
			}
			policyFile := filepath.Join(t.TempDir(), "operator-policy.json")
			if err := os.WriteFile(policyFile, []byte(`{"targets":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			config.ScopedWebhookReplayPolicyFile = policyFile
			if w := request(http.MethodGet, settingsPath, "", admin, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mode":"external"`) {
				t.Fatal("operator policy was not reported as read-only")
			}
			if w := request(http.MethodPut, settingsPath, `{"revision":"0","targets":[]}`, admin, ""); w.Code != http.StatusConflict {
				t.Fatal("operator policy was overwritten")
			}
			if w := request(http.MethodPost, replayPath, string(replay), admin, ""); w.Code != http.StatusForbidden {
				t.Fatalf("operator policy did not take precedence: %d", w.Code)
			}
			config.ScopedWebhookReplayPolicyFile = ""
			if w := request(http.MethodPost, replayPath, string(replay), admin, ""); w.Code != http.StatusOK {
				t.Fatalf("managed policy did not recover: %d", w.Code)
			}
			<-received
			if _, err := database.Exec(`DELETE FROM project_environments WHERE ID = ?`, envs[0]); err != nil {
				t.Fatal(err)
			}
			var remaining int
			if err := database.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, "ManagedWebhookReplayPolicyV1:"+envs[0]).Scan(&remaining); err != nil || remaining != 0 {
				t.Fatal("deleted environment retained replay settings")
			}
			if w := request(http.MethodGet, settingsPath, "", admin, ""); w.Code != http.StatusNotFound {
				t.Fatalf("deleted environment settings returned %d", w.Code)
			}
		})
	}
}
