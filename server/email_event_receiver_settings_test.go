package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	"github.com/coreydaley/messagepit/internal/emailcallback"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestManagedEmailEventReceivers(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
			oldOpen, oldLocal, oldInsecure := config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP
			oldPolicy, oldURL, oldKey, oldSigning, oldDelay := config.ScopedEmailCallbackPolicyFile, config.EmailWebhookURL, config.EmailWebhookPrivateKey(), config.EmailWebhookSigningKey, config.EmailWebhookEventDelay
			oldInbound := config.ScopedInboundEmailPolicyFile
			t.Cleanup(func() {
				config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
				config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP = oldOpen, oldLocal, oldInsecure
				config.ScopedEmailCallbackPolicyFile, config.EmailWebhookURL, config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = oldPolicy, oldURL, oldSigning, oldDelay
				config.ScopedInboundEmailPolicyFile = oldInbound
				config.SetEmailWebhookPrivateKey(oldKey)
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-event-receivers.db"))
			config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP = "", "/", mode == "open", mode == "local", true
			config.ScopedEmailCallbackPolicyFile, config.EmailWebhookURL, config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = "", "", "", 0
			config.ScopedInboundEmailPolicyFile = ""
			config.SetEmailWebhookPrivateKey(nil)
			var key *ecdsa.PrivateKey
			if mode == "local" {
				var err error
				key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				config.EmailWebhookSigningKey = "configured-synthetic-key"
				config.SetEmailWebhookPrivateKey(key)
			}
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
			group, err := storage.CreateGroup(ctx, "Email event receiver tests")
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
				name, recipient string
				safe, signed    bool
			}
			events := make(chan event, 16)
			release := make(chan struct{}, 1)
			var hold atomic.Bool
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				var payload []map[string]any
				valid := json.Unmarshal(body, &payload) == nil && len(payload) == 1 && r.Header.Get("X-MIM-DevLab-Simulation") == "true"
				var name, recipient string
				if valid {
					name, _ = payload[0]["event"].(string)
					recipient, _ = payload[0]["email"].(string)
				}
				for _, other := range []string{"to@example.test", "copy@example.test", "blind@example.test"} {
					if other != recipient && strings.Contains(string(body), other) {
						valid = false
					}
				}
				if strings.Contains(string(body), "Private synthetic body") {
					valid = false
				}
				signature, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Twilio-Email-Event-Webhook-Signature"))
				signed := false
				if key != nil && err == nil {
					digest := sha256.Sum256(append([]byte(r.Header.Get("X-Twilio-Email-Event-Webhook-Timestamp")), body...))
					signed = ecdsa.VerifyASN1(&key.PublicKey, digest[:], signature)
				}
				if key == nil && r.Header.Get("X-Twilio-Email-Event-Webhook-Signature") != "" {
					valid = false
				}
				events <- event{name, recipient, valid, signed}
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
			target := receiver.URL + "/events?secret=synthetic"
			router := apiRoutes()
			path := func(env string) string { return "/api/v1/environments/" + env + "/email-event-receiver-settings" }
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
			put := func(env, revision, receiverURL string) *httptest.ResponseRecorder {
				t.Helper()
				targets := []map[string]any{}
				if receiverURL != "" {
					targets = append(targets, map[string]any{"url": receiverURL, "allowed_ips": []string{"127.0.0.1/32"}})
				}
				body, _ := json.Marshal(map[string]any{"revision": revision, "targets": targets})
				return request(http.MethodPut, path(env), string(body), admin)
			}
			send := func(index int, subject string, copied bool) *httptest.ResponseRecorder {
				t.Helper()
				personalization := map[string]any{"to": []map[string]string{{"email": "to@example.test"}}}
				if copied {
					personalization["cc"] = []map[string]string{{"email": "copy@example.test"}}
					personalization["bcc"] = []map[string]string{{"email": "blind@example.test"}}
				}
				body, _ := json.Marshal(map[string]any{"from": map[string]string{"email": "sender@example.test"}, "subject": subject, "content": []map[string]string{{"type": "text/plain", "value": "Private synthetic body"}}, "personalizations": []any{personalization}})
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(string(body)))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", envs[index])
				} else {
					r.Header.Set("Authorization", "Bearer "+secrets[index])
				}
				w := httptest.NewRecorder()
				sendgrid.CreateMessage(w, r)
				return w
			}
			find := func(index int, subject string) string {
				t.Helper()
				messages, err := storage.ListEnvironmentMessages(envs[index], 0, 0, 100)
				if err != nil {
					t.Fatal(err)
				}
				for _, message := range messages {
					if message.Subject == subject {
						return message.ID
					}
				}
				t.Fatal("captured email not found")
				return ""
			}
			waitActivity := func(id string, completed, stopped int) {
				t.Helper()
				deadline := time.Now().Add(6 * time.Second)
				for time.Now().Before(deadline) {
					activity, err := storage.ReadEmailCallbackActivity(ctx, envs[0], id)
					if err == nil && activity.Completed == completed && activity.Stopped == stopped {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatal("email callbacks did not reach expected state")
			}
			incoming, _ := json.Marshal(map[string]any{"revision": "0", "targets": []any{map[string]any{"url": target, "allowed_ips": []string{"127.0.0.1/32"}}}})
			if w := request(http.MethodPut, "/api/v1/environments/"+envs[0]+"/incoming-email-receiver-settings", string(incoming), admin); w.Code != http.StatusOK {
				t.Fatal("incoming email receiver setup failed")
			}
			if w := send(0, "No policy", false); w.Code != http.StatusAccepted {
				t.Fatalf("no-policy capture: %d", w.Code)
			}
			id := find(0, "No policy")
			if activity, err := storage.ReadEmailCallbackActivity(ctx, envs[0], id); err != nil || activity.Total != 0 {
				t.Fatal("no-policy capture queued callbacks")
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
			if w := send(1, "Other environment", false); w.Code != http.StatusAccepted {
				t.Fatal("other environment capture failed")
			}
			other := find(1, "Other environment")
			if activity, err := storage.ReadEmailCallbackActivity(ctx, envs[1], other); err != nil || activity.Total != 0 {
				t.Fatal("approval crossed environments")
			}
			policy := filepath.Join(t.TempDir(), "operator.json")
			if err := os.WriteFile(policy, []byte(`{"targets":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			config.ScopedEmailCallbackPolicyFile = policy
			w := request(http.MethodGet, path(envs[0]), "", admin)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"external"`) || strings.Contains(w.Body.String(), target) {
				t.Fatal("operator mode disclosed managed settings")
			}
			if put(envs[0], "0", target).Code != http.StatusConflict || send(0, "Operator override", false).Code != http.StatusAccepted {
				t.Fatal("operator policy did not take precedence")
			}
			id = find(0, "Operator override")
			if activity, err := storage.ReadEmailCallbackActivity(ctx, envs[0], id); err != nil || activity.Total != 0 {
				t.Fatal("operator policy did not suppress managed callbacks")
			}
			config.ScopedEmailCallbackPolicyFile = ""
			storage.Close()
			upgrade := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			if _, err := upgrade.Exec(`DROP TRIGGER delete_environment_email_event_policy`); err != nil {
				t.Fatal(err)
			}
			if _, err := upgrade.Exec(`DELETE FROM schemas WHERE Version = '4.29.0'`); err != nil {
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
			if _, err := db.Exec(`CREATE TRIGGER reject_event_job BEFORE INSERT ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'private-marker'); END`); err != nil {
				t.Fatal(err)
			}
			if w := send(0, "Queue failure", true); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-marker") {
				t.Fatal("queue failure was not reported safely")
			}
			messages, err := storage.ListEnvironmentMessages(envs[0], 0, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range messages {
				if message.Subject == "Queue failure" {
					t.Fatal("queue failure left a capture")
				}
			}
			if _, err := db.Exec(`DROP TRIGGER reject_event_job`); err != nil {
				t.Fatal(err)
			}
			emailcallback.Start()
			if w := send(0, "Private recipients", true); w.Code != http.StatusAccepted {
				t.Fatalf("email capture: %d", w.Code)
			}
			id = find(0, "Private recipients")
			counts := map[string]map[string]int{}
			for range 6 {
				select {
				case event := <-events:
					if !event.safe || event.signed != (mode == "local") {
						t.Fatal("event privacy or signature was incorrect")
					}
					if counts[event.recipient] == nil {
						counts[event.recipient] = map[string]int{}
					}
					counts[event.recipient][event.name]++
				case <-time.After(5 * time.Second):
					t.Fatal("email events did not arrive")
				}
			}
			for _, recipient := range []string{"to@example.test", "copy@example.test", "blind@example.test"} {
				if len(counts[recipient]) != 2 || counts[recipient]["processed"] != 1 || counts[recipient]["delivered"] != 1 {
					t.Fatalf("incorrect events for %s", recipient)
				}
			}
			waitActivity(id, 3, 0)
			hold.Store(true)
			if w := send(0, "Withdrawn receiver", false); w.Code != http.StatusAccepted {
				t.Fatal("capture before removal failed")
			}
			id = find(0, "Withdrawn receiver")
			select {
			case event := <-events:
				if !event.safe {
					t.Fatal("invalid in-flight callback")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("callback was not sent")
			}
			revision, _ := get(envs[0])
			if put(envs[0], revision, "").Code != http.StatusOK {
				t.Fatal("receiver removal failed")
			}
			release <- struct{}{}
			waitActivity(id, 0, 1)
			select {
			case <-events:
				t.Fatal("removed receiver got a retry")
			default:
			}
			if w := send(0, "Empty policy", false); w.Code != http.StatusAccepted {
				t.Fatal("empty policy blocked capture")
			}
			id = find(0, "Empty policy")
			if activity, err := storage.ReadEmailCallbackActivity(ctx, envs[0], id); err != nil || activity.Total != 0 {
				t.Fatal("empty policy queued a callback")
			}
			revision, _ = get(envs[0])
			if put(envs[0], revision, target).Code != http.StatusOK {
				t.Fatal("receiver restoration failed")
			}
			if w := send(0, "Restored receiver", false); w.Code != http.StatusAccepted {
				t.Fatal("capture after restore failed")
			}
			id = find(0, "Restored receiver")
			for _, want := range []string{"processed", "delivered"} {
				select {
				case event := <-events:
					if event.name != want || !event.safe || event.signed != (mode == "local") {
						t.Fatalf("invalid %s event", want)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("restored callback did not arrive")
				}
			}
			waitActivity(id, 1, 0)
			if put(envs[1], "0", target).Code != http.StatusOK {
				t.Fatal("other environment setup failed")
			}
			if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, envs[0]); err != nil {
				t.Fatal(err)
			}
			var removed, retained int
			if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, "ManagedEmailEventPolicyV1:"+envs[0]).Scan(&removed); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM settings WHERE Key = ?`, "ManagedEmailEventPolicyV1:"+envs[1]).Scan(&retained); err != nil {
				t.Fatal(err)
			}
			if removed != 0 || retained != 1 {
				t.Fatalf("incorrect receiver cleanup: %d, %d", removed, retained)
			}
		})
	}
}
