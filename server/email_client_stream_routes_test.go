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
)

func TestEmailClientStreamRoutes(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldLocal, oldOpen := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldRoot, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "client-streams.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic streams")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("missing environment")
		}
		ids = append(ids, envs[0].ID)
	}
	issue := func(id string, role access.Role) string {
		t.Helper()
		_, secret, err := storage.IssueServiceToken(ctx, id, "synthetic", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	writer, viewer, other := issue(ids[0], access.Developer), issue(ids[0], access.Viewer), issue(ids[1], access.Developer)
	router := emailCaptureRoutes()
	request := func(method, path, body, secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Postmark-Server-Token", secret)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	create := `{"ID":"alerts","Name":"Alerts","MessageStreamType":"Transactional"}`
	if w := request(http.MethodPost, "/message-streams", create, viewer); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer create: %d", w.Code)
	}
	if w := request(http.MethodPost, "/message-streams", create, writer); w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "/message-streams/alerts", "", other); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `"ErrorCode":1226`) {
		t.Fatalf("cross-environment detail: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "/message-streams?MessageStreamType=Transactional", "", viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ID":"alerts"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	message := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"Synthetic","MessageStream":"alerts"}`
	if w := request(http.MethodPost, "/email", message, writer); w.Code != http.StatusOK {
		t.Fatalf("send: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "/message-streams/alerts/archive", `{}`, writer); w.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "/email", message, writer); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `"ErrorCode":1235`) {
		t.Fatalf("archived send: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "/message-streams/alerts/unarchive", `{}`, writer); w.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "/email", message, writer); w.Code != http.StatusOK {
		t.Fatalf("restored send: %d %s", w.Code, w.Body.String())
	}
}
