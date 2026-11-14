package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

var correlationAccessGateNumber atomic.Uint64

func TestCorrelationReadsRecheckAccessAndOwnership(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("devlab_correlation_gate_%d", correlationAccessGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("correlation read gate timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldTenant, oldWAL, oldMax := config.Database, config.TenantID, config.DisableWAL, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL, config.MaxMessages = oldDB, oldTenant, oldWAL, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "correlation-access.db"))
	config.TenantID, config.DisableWAL = "", false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic correlation access")
	if err != nil {
		t.Fatal(err)
	}
	var projectIDs, environments []string
	for _, name := range []string{"Allowed", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("fixture environment missing")
		}
		projectIDs, environments = append(projectIDs, project.ID), append(environments, envs[0].ID)
	}
	const username = "correlation-reader"
	if err := storage.CreateLocalUser(ctx, username, "synthetic-test-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, username, "synthetic-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, projectIDs[0], principal.Issuer, principal.Subject, access.Viewer); err != nil {
		t.Fatal(err)
	}
	token, _, err := storage.IssueServiceToken(ctx, environments[0], "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: environments[0], Role: access.Viewer}
	id, err := storage.StoreSMSInEnvironment(ctx, environments[0], "sender", "recipient", "synthetic-private-marker", "", "test-run")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE message_ownership RENAME TO message_ownership_backing`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE VIEW message_ownership AS SELECT Kind, RecordID, ` + function + `(EnvironmentID) AS EnvironmentID FROM message_ownership_backing`); err != nil {
		t.Fatal(err)
	}
	type change struct {
		name, mutation, restore string
		args, restoreArgs       []any
		service                 bool
	}
	cases := []change{
		{"grant removed", `DELETE FROM project_memberships WHERE ProjectID = ? AND Issuer = ? AND Subject = ?`, `INSERT INTO project_memberships (ProjectID, Issuer, Subject, Role) VALUES (?, ?, ?, 'viewer')`, []any{projectIDs[0], principal.Issuer, principal.Subject}, []any{projectIDs[0], principal.Issuer, principal.Subject}, false},
		{"token revoked", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, `UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, []any{token.ID}, []any{token.ID}, true},
		{"record moved", `UPDATE message_ownership_backing SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, `UPDATE message_ownership_backing SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, []any{environments[1], id}, []any{environments[0], id}, false},
	}
	router := apiRoutes()
	for _, suffix := range []string{"", "?limit=25", "/timeline?limit=25", "/timeline?cursor=&limit=25"} {
		for _, tc := range cases {
			t.Run(suffix+"/"+tc.name, func(t *testing.T) {
				makeRequest := func() *http.Request {
					requestCtx := websession.WithPrincipal(ctx, principal)
					if tc.service {
						requestCtx = websession.WithServicePrincipal(ctx, service)
					}
					return httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environments[0]+"/correlations/test-run"+suffix, nil).WithContext(requestCtx)
				}
				before := httptest.NewRecorder()
				router.ServeHTTP(before, makeRequest())
				if before.Code != http.StatusOK || !strings.Contains(before.Body.String(), id) {
					t.Fatalf("authorized read returned %d", before.Code)
				}
				for len(release) > 0 {
					<-release
				}
				armed.Store(true)
				defer func() {
					armed.Store(false)
					select {
					case release <- struct{}{}:
					default:
					}
				}()
				response, done := httptest.NewRecorder(), make(chan struct{})
				go func() { router.ServeHTTP(response, makeRequest()); close(done) }()
				select {
				case <-entered:
				case <-done:
					t.Fatal("read completed before the access change")
				case <-time.After(5 * time.Second):
					t.Fatal("read did not reach the gate")
				}
				result, err := db.Exec(tc.mutation, tc.args...)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if _, err := db.Exec(tc.restore, tc.restoreArgs...); err != nil {
						t.Errorf("restore synthetic access: %v", err)
					}
				}()
				if n, err := result.RowsAffected(); err != nil || n != 1 {
					t.Fatalf("access change affected %d rows: %v", n, err)
				}
				release <- struct{}{}
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("read did not finish after access changed")
				}
				if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), id) || strings.Contains(response.Body.String(), "synthetic-private-marker") {
					t.Errorf("read returned data after %s: HTTP %d", tc.name, response.Code)
				}
			})
		}
	}
}
