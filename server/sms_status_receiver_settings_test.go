package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestManagedSMSStatusReceivers(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
			oldOpen, oldLocal, oldInsecure := config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP
			oldPolicy, oldDelay, oldToken := config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken
			oldInbound := config.ScopedInboundSMSPolicyFile
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
				config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP = oldOpen, oldLocal, oldInsecure
				config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken = oldPolicy, oldDelay, oldToken
				config.ScopedInboundSMSPolicyFile = oldInbound
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "status-receivers.db"))
			config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP = "", "/", mode == "open", mode == "local", true
			config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken = "", 0, ""
			config.ScopedInboundSMSPolicyFile = ""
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
			group, err := storage.CreateGroup(ctx, "Status receiver tests")
			if err != nil {
				t.Fatal(err)
			}
			var envs, secrets []string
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
				_, secret, err := storage.IssueServiceToken(ctx, environments[0].ID, "sender", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				secrets = append(secrets, secret)
			}
			type event struct {
				status          string
				signed, hasBody bool
			}
			events := make(chan event, 12)
			release := make(chan struct{}, 1)
			var hold atomic.Bool
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- event{r.FormValue("MessageStatus"), r.Header.Get("X-Twilio-Signature") != "", r.Form.Has("Body")}
				if hold.CompareAndSwap(true, false) {
					select {
					case <-release:
					case <-time.After(3 * time.Second):
					}
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target := receiver.URL + "/status?secret=synthetic"
			router := apiRoutes()
			path := func(env string) string { return "/api/v1/environments/" + env + "/sms-status-receiver-settings" }
			request := func(method, endpoint, body string, principal websession.Principal) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, endpoint, strings.NewReader(body))
				r = r.WithContext(websession.WithPrincipal(r.Context(), principal))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			get := func(env string) (string, int) {
				t.Helper()
				w := request(http.MethodGet, path(env), "", admin)
				var data struct {
					Mode, Revision string
					Targets        []json.RawMessage
				}
				if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Mode != "managed" {
					t.Fatalf("settings read: %d", w.Code)
				}
				return data.Revision, len(data.Targets)
			}
			put := func(env, revision, url string) *httptest.ResponseRecorder {
				t.Helper()
				targets := []map[string]any{}
				if url != "" {
					targets = append(targets, map[string]any{"url": url, "allowed_ips": []string{"127.0.0.1/32"}})
				}
				body, _ := json.Marshal(map[string]any{"revision": revision, "targets": targets})
				return request(http.MethodPut, path(env), string(body), admin)
			}
			send := func(index int, callback string) *httptest.ResponseRecorder {
				t.Helper()
				form := url.Values{"From": {"+15550001111"}, "To": {"+15550002222"}, "Body": {"Synthetic body"}, "StatusCallback": {callback}}
				r := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json", strings.NewReader(form.Encode()))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", envs[index])
				} else {
					r.SetBasicAuth("ACsynthetic", secrets[index])
				}
				r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
				w := httptest.NewRecorder()
				twilio.CreateMessage(w, r)
				return w
			}
			messageID := func(w *httptest.ResponseRecorder) string {
				t.Helper()
				var body struct {
					SID string `json:"sid"`
				}
				if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.SID == "" {
					t.Fatalf("SMS capture: %d", w.Code)
				}
				return body.SID
			}
			waitReport := func(id string, want storage.CallbackState) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					report, err := storage.ReadSMSCallbackReport(ctx, envs[0], id)
					if err == nil && report != nil && report.State == want {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatal("callback did not reach expected state")
			}
			incoming, _ := json.Marshal(map[string]any{"revision": "0", "targets": []any{map[string]any{"url": target, "allowed_ips": []string{"127.0.0.1/32"}}}})
			if w := request(http.MethodPut, "/api/v1/environments/"+envs[0]+"/incoming-sms-receiver-settings", string(incoming), admin); w.Code != http.StatusOK {
				t.Fatal("incoming receiver setup failed")
			}
			id := messageID(send(0, target))
			if report, err := storage.ReadSMSCallbackReport(ctx, envs[0], id); err != nil || report != nil {
				t.Fatal("missing policy did not leave callback disabled")
			}
			if revision, count := get(envs[0]); revision != "0" || count != 0 {
				t.Fatal("initial settings not empty")
			}
			if mode == "local" && request(http.MethodGet, path(envs[0]), "", projectAdmin).Code != http.StatusForbidden {
				t.Fatal("project admin read workspace receiver settings")
			}
			if w := put(envs[0], "0", target); w.Code != http.StatusOK {
				t.Fatalf("save settings: %d", w.Code)
			}
			if w := put(envs[0], "0", ""); w.Code != http.StatusConflict {
				t.Fatal("stale update accepted")
			}
			if revision, count := get(envs[1]); revision != "0" || count != 0 {
				t.Fatal("approval crossed environments")
			}
			if id := messageID(send(1, target)); id == "" {
				t.Fatal("other environment capture failed")
			}
			select {
			case <-events:
				t.Fatal("approval crossed environments")
			default:
			}
			if w := send(0, receiver.URL+"/unapproved"); w.Code != http.StatusForbidden {
				t.Fatalf("unapproved callback: %d", w.Code)
			}
			policy := filepath.Join(t.TempDir(), "operator.json")
			if err := os.WriteFile(policy, []byte(`{"targets":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			config.ScopedCallbackPolicyFile = policy
			w := request(http.MethodGet, path(envs[0]), "", admin)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"external"`) || strings.Contains(w.Body.String(), target) {
				t.Fatal("operator mode disclosed managed settings")
			}
			if put(envs[0], "0", target).Code != http.StatusConflict || send(0, target).Code != http.StatusForbidden {
				t.Fatal("operator policy did not take precedence")
			}
			config.ScopedCallbackPolicyFile = ""
			storage.Close()
			upgrade := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			if _, err := upgrade.Exec(`DROP TRIGGER delete_environment_sms_status_policy`); err != nil {
				t.Fatal(err)
			}
			if _, err := upgrade.Exec(`DELETE FROM schemas WHERE Version = '4.28.0'`); err != nil {
				t.Fatal(err)
			}
			if err := upgrade.Close(); err != nil {
				t.Fatal(err)
			}
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			db := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			defer db.Close()
			if revision, count := get(envs[0]); revision == "0" || count != 1 {
				t.Fatal("settings did not persist")
			}
			if _, err := db.Exec(`CREATE TRIGGER reject_status_job BEFORE INSERT ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'private-marker'); END`); err != nil {
				t.Fatal(err)
			}
			before, err := storage.ListEnvironmentSMS(envs[0], 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			if w := send(0, target); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-marker") {
				t.Fatal("queue failure was not reported safely")
			}
			after, err := storage.ListEnvironmentSMS(envs[0], 0, 100)
			if err != nil || len(before) != len(after) {
				t.Fatal("queue failure left a capture")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_status_job`); err != nil {
				t.Fatal(err)
			}
			hold.Store(true)
			id = messageID(send(0, target))
			select {
			case event := <-events:
				if event.status != "queued" || event.hasBody || event.signed != (mode == "local") {
					t.Fatal("callback status, signature or body was incorrect")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("callback was not sent")
			}
			revision, _ := get(envs[0])
			if put(envs[0], revision, "").Code != http.StatusOK {
				t.Fatal("receiver removal failed")
			}
			if w := send(0, target); w.Code != http.StatusForbidden {
				t.Fatal("removed receiver accepted a new callback")
			}
			release <- struct{}{}
			waitReport(id, storage.CallbackStopped)
			select {
			case <-events:
				t.Fatal("removed receiver got a retry")
			default:
			}
			revision, _ = get(envs[0])
			if put(envs[0], revision, target).Code != http.StatusOK {
				t.Fatal("receiver restoration failed")
			}
			id = messageID(send(0, target))
			for _, want := range []string{"queued", "sent", "delivered"} {
				select {
				case event := <-events:
					if event.status != want || event.hasBody || event.signed != (mode == "local") {
						t.Fatalf("unexpected callback for %s", want)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("restored callback did not arrive")
				}
			}
			waitReport(id, storage.CallbackCompleted)
			if put(envs[1], "0", target).Code != http.StatusOK {
				t.Fatal("other environment setup failed")
			}
			if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, envs[0]); err != nil {
				t.Fatal(err)
			}
			var removed, retained int
			if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, "ManagedSMSStatusPolicyV1:"+envs[0]).Scan(&removed); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, "ManagedSMSStatusPolicyV1:"+envs[1]).Scan(&retained); err != nil {
				t.Fatal(err)
			}
			if removed != 0 || retained != 1 {
				t.Fatal("environment cleanup removed the wrong settings")
			}
		})
	}
}
