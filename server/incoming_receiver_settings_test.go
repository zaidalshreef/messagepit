package server

import (
	"context"
	"encoding/json"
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
	"github.com/coreydaley/messagepit/internal/emailcallback"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestManagedIncomingReceiverSettings(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
			oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
			oldSMS, oldEmail, oldEvents := config.ScopedInboundSMSPolicyFile, config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
				config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal
				config.ScopedInboundSMSPolicyFile, config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = oldSMS, oldEmail, oldEvents
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "incoming-receivers.db"))
			config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth = "", "/", mode == "open", mode == "local"
			config.ScopedInboundSMSPolicyFile, config.ScopedInboundEmailPolicyFile, config.ScopedEmailCallbackPolicyFile = "", "", ""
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
			group, err := storage.CreateGroup(ctx, "Incoming receiver tests")
			if err != nil {
				t.Fatal(err)
			}
			var envs []string
			for _, name := range []string{"First", "Second"} {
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
			seen := make(chan string, 8)
			release := make(chan struct{}, 1)
			var hold atomic.Bool
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.URL.Path
				if hold.CompareAndSwap(true, false) {
					select {
					case <-release:
					case <-time.After(3 * time.Second):
					}
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer receiver.Close()
			targets := map[string]string{"sms": receiver.URL + "/sms", "email": receiver.URL + "/email"}
			router := apiRoutes()
			request := func(method, path, payload string, actor websession.Principal) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, strings.NewReader(payload))
				r = r.WithContext(websession.WithPrincipal(r.Context(), actor))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			settingPath := func(env, kind string) string {
				return "/api/v1/environments/" + env + "/incoming-" + kind + "-receiver-settings"
			}
			get := func(env, kind string) (string, int) {
				t.Helper()
				w := request(http.MethodGet, settingPath(env, kind), "", admin)
				var result struct {
					Mode, Revision string
					Targets        []json.RawMessage
				}
				if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Mode != "managed" {
					t.Fatalf("read %s settings returned %d", kind, w.Code)
				}
				return result.Revision, len(result.Targets)
			}
			put := func(env, kind, revision, target string) *httptest.ResponseRecorder {
				t.Helper()
				list := []map[string]any{}
				if target != "" {
					list = append(list, map[string]any{"url": target, "allowed_ips": []string{"127.0.0.1/32"}})
				}
				body, _ := json.Marshal(map[string]any{"revision": revision, "targets": list})
				return request(http.MethodPut, settingPath(env, kind), string(body), admin)
			}
			raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n\r\nPrivate body")
			record, err := storage.StoreInEnvironment(ctx, envs[0], &raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			simulationActor := admin
			if mode == "local" {
				simulationActor = projectAdmin
			}
			simulationRequest := func(kind, target string) *httptest.ResponseRecorder {
				var path string
				var body []byte
				if kind == "sms" {
					path = "/api/v1/environments/" + envs[0] + "/sms/incoming"
					body, _ = json.Marshal(map[string]string{"from": "+15550001111", "to": "+15550002222", "body": "Synthetic inbound", "account_id": "ACsynthetic", "callback_url": target})
				} else {
					path = "/api/v1/environments/" + envs[0] + "/messages/" + record + "/incoming"
					body, _ = json.Marshal(map[string]string{"recipient": "receiver@example.test", "callback_url": target})
				}
				return request(http.MethodPost, path, string(body), simulationActor)
			}
			for _, kind := range []string{"sms", "email"} {
				if revision, count := get(envs[0], kind); revision != "0" || count != 0 {
					t.Fatal("settings were not initially empty")
				}
				if mode == "local" {
					if request(http.MethodGet, settingPath(envs[0], kind), "", projectAdmin).Code != http.StatusForbidden || request(http.MethodPut, settingPath(envs[0], kind), `{"revision":"0","targets":[]}`, projectAdmin).Code != http.StatusForbidden {
						t.Fatal("project admin managed workspace approvals")
					}
				} else {
					r := httptest.NewRequest(http.MethodPut, settingPath(envs[0], kind), strings.NewReader(`{"revision":"0","targets":[]}`))
					r.Header.Set("Origin", "https://other.example.test")
					r = r.WithContext(websession.WithPrincipal(r.Context(), admin))
					w := httptest.NewRecorder()
					router.ServeHTTP(w, r)
					if w.Code != http.StatusForbidden {
						t.Fatal("cross-origin settings change was accepted")
					}
				}
				for _, invalid := range []string{`{"revision":"0","targets":[],"targets":[]}`, `{"revision":"0","targets":[{"url":"http://127.0.0.1/","allowed_ips":["invalid"]}]}`} {
					if w := request(http.MethodPut, settingPath(envs[0], kind), invalid, admin); w.Code != http.StatusBadRequest {
						t.Fatalf("invalid %s settings accepted: %d", kind, w.Code)
					}
				}
				if w := put(envs[0], kind, "0", targets[kind]); w.Code != http.StatusOK {
					t.Fatalf("save %s: %d", kind, w.Code)
				}
				if kind == "sms" && simulationRequest("email", targets["sms"]).Code != http.StatusServiceUnavailable {
					t.Fatal("SMS approval enabled incoming email")
				}
				if w := put(envs[0], kind, "0", ""); w.Code != http.StatusConflict {
					t.Fatalf("stale %s settings: %d", kind, w.Code)
				}
				if revision, count := get(envs[1], kind); revision != "0" || count != 0 {
					t.Fatal("settings crossed environment")
				}
			}
			storage.Close()
			upgradeDB := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			if _, err := upgradeDB.Exec(`DROP TRIGGER delete_environment_incoming_receiver_policies`); err != nil {
				t.Fatal(err)
			}
			if _, err := upgradeDB.Exec(`DELETE FROM schemas WHERE Version = '4.27.0'`); err != nil {
				t.Fatal(err)
			}
			if err := upgradeDB.Close(); err != nil {
				t.Fatal(err)
			}
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			db := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			defer db.Close()
			for _, kind := range []string{"sms", "email"} {
				revision, count := get(envs[0], kind)
				if revision == "0" || count != 1 {
					t.Fatal("receiver settings did not persist")
				}
				if _, err := db.Exec(`CREATE TRIGGER fail_incoming_receiver BEFORE UPDATE ON settings WHEN NEW.Key LIKE 'ManagedIncoming%PolicyV1:%' BEGIN SELECT RAISE(ABORT, 'private-marker'); END`); err != nil {
					t.Fatal(err)
				}
				if w := put(envs[0], kind, revision, ""); w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "private-marker") {
					t.Fatal("storage error was not safe")
				}
				if _, err := db.Exec(`DROP TRIGGER fail_incoming_receiver`); err != nil {
					t.Fatal(err)
				}
				if after, count := get(envs[0], kind); after != revision || count != 1 {
					t.Fatal("failed update changed settings")
				}
			}
			policyPath := filepath.Join(t.TempDir(), "operator.json")
			if err := os.WriteFile(policyPath, []byte(`{"targets":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			for _, item := range []struct {
				kind string
				file *string
			}{{"sms", &config.ScopedInboundSMSPolicyFile}, {"email", &config.ScopedInboundEmailPolicyFile}} {
				*item.file = policyPath
				w := request(http.MethodGet, settingPath(envs[0], item.kind), "", admin)
				if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"external"`) || strings.Contains(w.Body.String(), targets[item.kind]) {
					t.Fatal("operator mode disclosed managed settings")
				}
				if w := put(envs[0], item.kind, "0", targets[item.kind]); w.Code != http.StatusConflict {
					t.Fatal("operator policy did not override settings")
				}
				if w := simulationRequest(item.kind, targets[item.kind]); w.Code != http.StatusForbidden {
					t.Fatalf("operator policy did not block %s delivery: %d", item.kind, w.Code)
				}
				*item.file = ""
			}
			emailcallback.Start()
			simulate := func(kind string) string {
				t.Helper()
				w := simulationRequest(kind, targets[kind])
				var result struct {
					ID string `json:"id"`
				}
				if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" {
					t.Fatalf("simulate %s: %d", kind, w.Code)
				}
				return result.ID
			}
			waitFor := func(check func() bool) {
				t.Helper()
				deadline := time.Now().Add(6 * time.Second)
				for time.Now().Before(deadline) {
					if check() {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatal("callback did not reach expected state")
			}
			for _, kind := range []string{"sms", "email"} {
				hold.Store(true)
				id := simulate(kind)
				select {
				case path := <-seen:
					if path != "/"+kind {
						t.Fatal("callback reached the wrong receiver")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("callback was not sent")
				}
				revision, _ := get(envs[0], kind)
				if w := put(envs[0], kind, revision, ""); w.Code != http.StatusOK {
					t.Fatal("unable to remove receiver")
				}
				if w := simulationRequest(kind, targets[kind]); w.Code != http.StatusForbidden {
					t.Fatalf("removed receiver accepted a new %s request: %d", kind, w.Code)
				}
				release <- struct{}{}
				waitFor(func() bool {
					if kind == "sms" {
						report, err := storage.ReadSMSCallbackReport(ctx, envs[0], id)
						return err == nil && report != nil && report.State == storage.CallbackStopped
					}
					activity, err := storage.ReadEmailCallbackActivity(ctx, envs[0], record)
					return err == nil && activity.Stopped == 1
				})
				select {
				case path := <-seen:
					t.Fatalf("removed receiver got a retry: %s", path)
				default:
				}
				revision, _ = get(envs[0], kind)
				if w := put(envs[0], kind, revision, targets[kind]); w.Code != http.StatusOK {
					t.Fatal("unable to restore receiver")
				}
				id = simulate(kind)
				select {
				case path := <-seen:
					if path != "/"+kind {
						t.Fatal("restored callback reached wrong receiver")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("restored callback was not sent")
				}
				waitFor(func() bool {
					if kind == "sms" {
						report, err := storage.ReadSMSCallbackReport(ctx, envs[0], id)
						return err == nil && report != nil && report.State == storage.CallbackCompleted
					}
					activity, err := storage.ReadEmailCallbackActivity(ctx, envs[0], record)
					return err == nil && activity.Completed == 1
				})
			}
			for _, kind := range []string{"sms", "email"} {
				if w := put(envs[1], kind, "0", targets[kind]); w.Code != http.StatusOK {
					t.Fatal("unable to set other environment")
				}
			}
			if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, envs[0]); err != nil {
				t.Fatal(err)
			}
			for _, prefix := range []string{"ManagedIncomingSMSPolicyV1:", "ManagedIncomingEmailPolicyV1:"} {
				var removed, retained int
				if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, prefix+envs[0]).Scan(&removed); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, prefix+envs[1]).Scan(&retained); err != nil {
					t.Fatal(err)
				}
				if removed != 0 || retained != 1 {
					t.Fatalf("incorrect cleanup for %s", prefix)
				}
			}
		})
	}
}
