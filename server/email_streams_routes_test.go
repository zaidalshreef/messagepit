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
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEnvironmentEmailStreamsRoutes(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldLocal, oldOpen := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldRoot, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "streams.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic streams")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("missing environment")
	}
	environment := environments[0].ID
	issue := func(role access.Role) storage.ServiceToken {
		t.Helper()
		token, _, err := storage.IssueServiceToken(ctx, environment, "synthetic", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	writer, viewer := issue(access.Developer), issue(access.Viewer)
	router := apiRoutes()
	request := func(method, path, body string, token storage.ServiceToken) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/environments/"+environment+path, strings.NewReader(body))
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	create := `{"id":"alerts","name":"Alerts","description":""}`
	if w := request(http.MethodPost, "/email-streams", create, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer create: %d", w.Code)
	}
	if w := request(http.MethodPost, "/email-streams", create, writer); w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "/email-streams", "", viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"alerts"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "/email-suppressions?stream=alerts", `{"email":"blocked@example.test"}`, writer); w.Code != http.StatusNoContent {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "/email-suppressions?stream=alerts", "", viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "blocked@example.test") {
		t.Fatalf("recipients: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPut, "/email-streams/alerts", `{"name":"Alerts","description":"","revision":1,"archived":true}`, writer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"archived":true`) {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
}
