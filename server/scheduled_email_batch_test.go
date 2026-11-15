package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScheduledEmailBatchControlAPI(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-batch-api.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Scheduled batch API")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	var projects []string
	for _, name := range []string{"First", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("environment missing")
		}
		envs = append(envs, items[0].ID)
		projects = append(projects, project.ID)
	}
	issue := func(environment string, role access.Role) storage.ServiceToken {
		t.Helper()
		token, _, err := storage.IssueServiceToken(ctx, environment, "batch API fixture", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	writer, viewer, other := issue(envs[0], access.Developer), issue(envs[0], access.Viewer), issue(envs[1], access.Developer)
	batch, err := storage.CreateScheduledEmailBatch(ctx, envs[0], writer.ID)
	if err != nil {
		t.Fatal(err)
	}
	capture := storage.EmailCapture{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Batch API fixture\r\n\r\nSynthetic")}
	if err := storage.StoreTimedEmailCapturesInBatch(ctx, envs[0], writer.ID, batch.ID, []storage.TimedEmailCapture{{Capture: capture, Due: time.Now().Add(time.Hour)}}, nil, false); err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(method, environment, batchID, body string, token storage.ServiceToken) *httptest.ResponseRecorder {
		t.Helper()
		path := "/api/v1/environments/" + environment + "/scheduled-email-batches/" + batchID
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	list := func(token storage.ServiceToken) []storage.ScheduledEmail {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+envs[0]+"/scheduled-emails", nil)
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var result struct {
			Scheduled []storage.ScheduledEmail `json:"scheduled"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Scheduled) != 1 {
			t.Fatalf("scheduled list returned %d", w.Code)
		}
		return result.Scheduled
	}
	if got := list(viewer)[0]; got.BatchID != batch.ID || got.BatchStatus != "" {
		t.Fatal("viewer did not see the active batch")
	}
	const pause = `{"expected_status":"","status":"pause"}`
	if w := request(http.MethodPatch, envs[0], batch.ID, pause, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer changed a batch: %d", w.Code)
	}
	if w := request(http.MethodPatch, envs[1], batch.ID, pause, other); w.Code != http.StatusNotFound {
		t.Fatalf("other environment changed a batch: %d", w.Code)
	}
	for _, invalid := range []string{`{}`, `{"expected_status":null,"status":"pause"}`, `{"expected_status":"","status":"pause","status":"cancel"}`, `{"expected_status":"","STATUS":"pause"}`, `{"expected_status":"","status":"unknown"}`} {
		if w := request(http.MethodPatch, envs[0], batch.ID, invalid, writer); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid transition returned %d", w.Code)
		}
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, pause, writer); w.Code != http.StatusNoContent || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pause returned %d", w.Code)
	}
	if got := list(viewer)[0]; got.BatchStatus != "pause" {
		t.Fatal("paused status was not visible")
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, pause, writer); w.Code != http.StatusConflict {
		t.Fatalf("stale pause returned %d", w.Code)
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, `{"expected_status":"pause","status":"cancel"}`, writer); w.Code != http.StatusNoContent {
		t.Fatalf("cancellation returned %d", w.Code)
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, `{"expected_status":"pause","status":""}`, writer); w.Code != http.StatusConflict {
		t.Fatalf("stale resume returned %d", w.Code)
	}
	if got := list(viewer)[0]; got.BatchStatus != "cancel" {
		t.Fatal("stale resume changed the canceled batch")
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, `{"expected_status":"cancel","status":""}`, writer); w.Code != http.StatusNoContent {
		t.Fatalf("undo cancellation returned %d", w.Code)
	}
	if err := storage.CreateLocalUser(ctx, "batch-developer", "synthetic-test-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, "batch-developer", "synthetic-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, projects[0], principal.Issuer, principal.Subject, access.Developer); err != nil {
		t.Fatal(err)
	}
	humanPath := "/api/v1/environments/" + envs[0] + "/scheduled-email-batches/" + batch.ID
	humanRequest := httptest.NewRequest(http.MethodPatch, humanPath, strings.NewReader(pause))
	humanRequest = humanRequest.WithContext(websession.WithPrincipal(humanRequest.Context(), principal))
	humanResult := httptest.NewRecorder()
	router.ServeHTTP(humanResult, humanRequest)
	if humanResult.Code != http.StatusNoContent {
		t.Fatalf("authorized local user could not pause: %d", humanResult.Code)
	}
	body := &emailEventReadHook{reader: strings.NewReader(`{"expected_status":"pause","status":""}`), once: func() {
		if err := storage.RemoveGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
			t.Error(err)
		}
	}}
	humanRequest = httptest.NewRequest(http.MethodPatch, humanPath, body)
	humanRequest = humanRequest.WithContext(websession.WithPrincipal(humanRequest.Context(), principal))
	humanResult = httptest.NewRecorder()
	router.ServeHTTP(humanResult, humanRequest)
	if humanResult.Code != http.StatusNotFound || list(viewer)[0].BatchStatus != "pause" {
		t.Fatal("revoked local grant changed a batch")
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, `{"expected_status":"pause","status":""}`, writer); w.Code != http.StatusNoContent {
		t.Fatalf("authorized resume returned %d", w.Code)
	}
	if err := storage.RevokeServiceToken(ctx, envs[0], writer.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodPatch, envs[0], batch.ID, pause, writer); w.Code != http.StatusNotFound {
		t.Fatalf("revoked writer changed a batch: %d", w.Code)
	}
}

func TestStandaloneScheduledEmailBatchControlAPI(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "standalone-batch-api.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", false, false
	setup()
	defer storage.Close()
	batch, err := storage.CreateScheduledEmailBatch(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/api/v1/scheduled-email-batches/"+batch.ID, strings.NewReader(body)))
		return w
	}
	if w := request(`{"expected_status":"","status":"pause"}`); w.Code != http.StatusNoContent {
		t.Fatalf("standalone pause returned %d", w.Code)
	}
	config.OpenWorkspace = true
	if w := request(`{"expected_status":"pause","status":""}`); w.Code != http.StatusNotFound {
		t.Fatal("standalone batch control was exposed in workspace mode")
	}
}
