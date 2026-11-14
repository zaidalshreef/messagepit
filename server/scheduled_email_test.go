package server

import (
	"context"
	"database/sql"
	"fmt"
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

func TestScheduledEmailAPIAccess(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "scheduled-api.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Scheduled API")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("environment missing")
		}
		environments = append(environments, items[0].ID)
	}
	issue := func(environment string, role access.Role) storage.ServiceToken {
		token, _, err := storage.IssueServiceToken(ctx, environment, "scheduled fixture", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	writer, viewer, other := issue(environments[0], access.Developer), issue(environments[0], access.Viewer), issue(environments[1], access.Developer)
	capture := storage.EmailCapture{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Scheduled API fixture\r\n\r\nSynthetic")}
	item, err := storage.QueueEmailCaptures(ctx, environments[0], writer.ID, []storage.EmailCapture{capture}, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(method, environment, suffix string, token storage.ServiceToken) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/environments/"+environment+"/scheduled-emails"+suffix, nil)
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request(http.MethodGet, environments[0], "", viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), item.ID) {
		t.Fatalf("viewer could not list queued email: %d", w.Code)
	}
	if w := request(http.MethodGet, environments[0], "", other); w.Code != http.StatusNotFound {
		t.Fatal("another environment read the queue")
	}
	if w := request(http.MethodDelete, environments[0], "/"+item.ID, viewer); w.Code != http.StatusNotFound {
		t.Fatal("viewer canceled queued email")
	}
	if w := request(http.MethodDelete, environments[1], "/"+item.ID, other); w.Code != http.StatusNotFound {
		t.Fatal("another environment canceled queued email")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_scheduled_writer AFTER DELETE ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, writer.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodDelete, environments[0], "/"+item.ID, writer); w.Code != http.StatusNotFound {
		t.Fatalf("revoked writer canceled queued email: %d", w.Code)
	}
	if list, err := storage.ListScheduledEmails(ctx, environments[0]); err != nil || len(list) != 1 {
		t.Fatal("credential change did not roll back cancellation")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_scheduled_writer`); err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodDelete, environments[0], "/"+item.ID, writer); w.Code != http.StatusNoContent {
		t.Fatalf("authorized cancellation returned %d", w.Code)
	}
	if w := request(http.MethodDelete, environments[0], "/"+item.ID, writer); w.Code != http.StatusNotFound {
		t.Fatal("already canceled email returned success")
	}
}

func TestStandaloneScheduledEmailAPI(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "standalone-scheduled-api.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", false, false
	setup()
	defer storage.Close()
	capture := storage.EmailCapture{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Standalone fixture\r\n\r\nSynthetic")}
	item, err := storage.QueueEmailCaptures(context.Background(), "", "", []storage.EmailCapture{capture}, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(method, suffix string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/scheduled-emails"+suffix, nil))
		return w
	}
	if w := request(http.MethodGet, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), item.ID) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("standalone queue list returned %d", w.Code)
	}
	config.OpenWorkspace = true
	if w := request(http.MethodGet, ""); w.Code != http.StatusNotFound {
		t.Fatal("standalone queue was exposed in shared mode")
	}
	if w := request(http.MethodDelete, "/"+item.ID); w.Code != http.StatusNotFound {
		t.Fatal("standalone cancellation was exposed in shared mode")
	}
	config.OpenWorkspace = false
	if w := request(http.MethodDelete, "/"+item.ID); w.Code != http.StatusNoContent || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("standalone cancellation returned %d", w.Code)
	}
	if w := request(http.MethodDelete, "/"+item.ID); w.Code != http.StatusNotFound {
		t.Fatal("already canceled standalone item returned success")
	}
}
