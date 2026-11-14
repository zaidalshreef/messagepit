package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestNativeSMSBodyClearing(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
			})
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "sms-body.db"))
			config.TenantID, config.LocalAuth, config.OpenWorkspace = "", mode == "local", mode == "open"
			setup()
			defer storage.Close()
			ctx := context.Background()
			var env, other, id, foreign string
			var writer, viewer storage.ServiceToken
			if mode == "standalone" {
				var err error
				id, err = storage.StoreSMS("sender", "recipient", strings.Repeat("a", 161), "account")
				if err != nil {
					t.Fatal(err)
				}
			} else {
				group, err := storage.CreateGroup(ctx, "Synthetic body updates")
				if err != nil {
					t.Fatal(err)
				}
				for i, target := range []*string{&env, &other} {
					project, err := storage.CreateProject(ctx, group.ID, []string{"First", "Other"}[i])
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatal("missing environment")
					}
					*target = envs[0].ID
				}
				id, err = storage.StoreSMSInEnvironment(ctx, env, "sender", "recipient", strings.Repeat("a", 161), "account", "")
				if err != nil {
					t.Fatal(err)
				}
				foreign, err = storage.StoreSMSInEnvironment(ctx, other, "sender", "recipient", "other environment", "account", "")
				if err != nil {
					t.Fatal(err)
				}
				if mode == "local" {
					writer, _, err = storage.IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					viewer, _, err = storage.IssueServiceToken(ctx, env, "viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			router := apiRoutes()
			request := func(path string, token storage.ServiceToken) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodDelete, path, nil)
				if mode == "open" {
					r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true}))
				} else if mode == "local" {
					r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				return w
			}
			path := "/api/v1/sms/message/" + id + "/body"
			if mode != "standalone" {
				if w := request(path, writer); w.Code != http.StatusNotFound {
					t.Fatal("standalone route was available in a workspace")
				}
				path = "/api/v1/environments/" + env + "/sms/" + id + "/body"
				if w := request("/api/v1/environments/"+env+"/sms/"+foreign+"/body", writer); w.Code != http.StatusNotFound {
					t.Fatal("another environment's message was modified")
				}
				if mode == "local" {
					if w := request(path, viewer); w.Code != http.StatusNotFound {
						t.Fatal("viewer could clear a message body")
					}
				}
			}
			var checkCallbacks func()
			if mode == "local" {
				database := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
				defer database.Close()
				for _, statement := range []struct {
					query string
					args  []any
				}{
					{`UPDATE sms_mailbox SET Direction = 'inbound' WHERE ID = ?`, []any{id}},
					{`INSERT INTO sms_callback_reports (RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, 'pending', '[]', 0)`, []any{id, env}},
					{`INSERT INTO sms_callback_jobs (RecordID, EnvironmentID, TokenID, CallbackURL, Events, Step, Attempt, DelayMS, NextAt) VALUES (?, ?, '', 'http://127.0.0.1/status', 'private-pending-body', 0, 0, 0, 0)`, []any{id, env}},
					{`CREATE TRIGGER synthetic_redact_revocation AFTER UPDATE OF Body ON sms_mailbox BEGIN UPDATE service_tokens SET Revoked = 1 WHERE Role = 'developer'; END`, nil},
				} {
					if _, err := database.Exec(statement.query, statement.args...); err != nil {
						t.Fatal(err)
					}
				}
				if w := request(path, writer); w.Code != http.StatusNotFound {
					t.Fatalf("revocation during update returned %d", w.Code)
				}
				if message, err := storage.GetSMS(id); err != nil || message.Body != strings.Repeat("a", 161) {
					t.Fatal("revocation did not roll back the body update")
				}
				if _, err := storage.ActiveServiceToken(ctx, writer.ID); err != nil {
					t.Fatal("rollback did not restore the test credential")
				}
				if _, err := database.Exec(`DROP TRIGGER synthetic_redact_revocation`); err != nil {
					t.Fatal(err)
				}
				checkCallbacks = func() {
					var jobs int
					var report string
					if err := database.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs WHERE RecordID = ?`, id).Scan(&jobs); err != nil || jobs != 0 {
						t.Error("pending incoming callback was not removed")
					}
					if err := database.QueryRow(`SELECT State FROM sms_callback_reports WHERE RecordID = ?`, id).Scan(&report); err != nil || report != "stopped" {
						t.Error("incoming callback report was not stopped")
					}
				}
			}
			w := request(path, writer)
			if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("body clearing returned %d", w.Code)
			}
			message, err := storage.GetSMS(id)
			if err != nil || message.Body != "" || message.From != "sender" || message.OriginalSegments != 2 {
				t.Fatal("body clearing did not preserve the record and segment estimate")
			}
			if checkCallbacks != nil {
				checkCallbacks()
			}
			if mode != "standalone" {
				message, err := storage.GetSMS(foreign)
				if err != nil || message.Body != "other environment" {
					t.Fatal("another environment's message changed")
				}
			}
		})
	}
}
