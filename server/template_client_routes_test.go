package server

import (
	"context"
	"encoding/json"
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

func TestEmailCaptureTemplateReadRoutes(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "client-templates.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()

	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic template routes")
	if err != nil {
		t.Fatal(err)
	}
	envs := make([]string, 0, 2)
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("environment missing")
		}
		envs = append(envs, items[0].ID)
	}
	writer, writerSecret, err := storage.IssueServiceToken(ctx, envs[0], "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, viewer, err := storage.IssueServiceToken(ctx, envs[0], "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := storage.IssueServiceToken(ctx, envs[1], "other", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: writer.ID, EnvironmentID: writer.EnvironmentID, Role: writer.Role})
	if _, err := storage.CreateEmailTemplate(actor, envs[0], storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "Private body"}); err != nil {
		t.Fatal(err)
	}

	router := emailCaptureRoutes()
	request := func(method, path, token string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		if token != "" {
			r.Header.Set("X-Postmark-Server-Token", token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	var page struct {
		TotalCount int
		Templates  []struct {
			TemplateID int64 `json:"TemplateId"`
		}
	}
	w := request(http.MethodGet, "/templates?count=1&offset=0", viewer)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.TotalCount != 1 || len(page.Templates) != 1 || page.Templates[0].TemplateID == 0 {
		t.Fatalf("list route returned %d or invalid page", w.Code)
	}
	for _, identifier := range []string{"welcome", fmt.Sprint(page.Templates[0].TemplateID)} {
		w := request(http.MethodGet, "/templates/"+identifier, viewer)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Private body") {
			t.Fatalf("detail route %s returned %d", identifier, w.Code)
		}
	}
	if w := request(http.MethodGet, "/templates/welcome", other); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Private body") {
		t.Fatalf("detail route crossed environments: %d", w.Code)
	}
	if w := request(http.MethodGet, "/templates", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list returned %d", w.Code)
	}
	if w := request(http.MethodPost, "/templates/", viewer); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer create via SDK route returned %d", w.Code)
	}
	if w := request(http.MethodPost, "/templates/welcome", viewer); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unsupported template method returned %d", w.Code)
	}
	rCreate := httptest.NewRequest(http.MethodPost, "/templates", strings.NewReader(`{"Name":"Receipt","Alias":"receipt","Subject":"Receipt {{name}}","TextBody":"Hello {{name}}"}`))
	rCreate.RemoteAddr = "127.0.0.1:1234"
	rCreate.Header.Set("Content-Type", "application/json")
	rCreate.Header.Set("X-Postmark-Server-Token", writerSecret)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, rCreate)
	var created struct {
		TemplateID int64 `json:"TemplateId"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.TemplateID == 0 {
		t.Fatalf("create route returned %d: %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, fmt.Sprintf("/templates/%d", created.TemplateID), viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Receipt {{name}}") {
		t.Fatalf("created template read returned %d", w.Code)
	}
	for _, alias := range []string{"validate", "push"} {
		item, err := storage.CreateEmailTemplate(actor, envs[0], storage.EmailTemplate{Name: alias, Reference: alias, Subject: "Reserved", Text: "Keep"})
		if err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{http.MethodPut, http.MethodDelete} {
			if w := request(method, "/templates/"+alias, writerSecret); w.Code != http.StatusMethodNotAllowed {
				t.Fatalf("reserved %s %s returned %d", method, alias, w.Code)
			}
		}
		if w := request(http.MethodGet, "/templates/"+alias, viewer); w.Code != http.StatusOK {
			t.Fatalf("reserved alias read returned %d", w.Code)
		}
		selected, identity, err := storage.GetEmailClientTemplate(ctx, envs[0], alias)
		if err != nil || selected.ID != item.ID {
			t.Fatalf("could not resolve reserved alias identity: %v", err)
		}
		numericID := identity.ClientID
		update := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/templates/%d", numericID), strings.NewReader(`{"Name":"Edited"}`))
		update.RemoteAddr = "127.0.0.1:1234"
		update.Header.Set("Content-Type", "application/json")
		update.Header.Set("X-Postmark-Server-Token", writerSecret)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, update)
		if w.Code != http.StatusOK {
			t.Fatalf("reserved alias numeric update returned %d", w.Code)
		}
		if w := request(http.MethodDelete, fmt.Sprintf("/templates/%d", numericID), writerSecret); w.Code != http.StatusOK {
			t.Fatalf("reserved alias numeric delete returned %d", w.Code)
		}
	}
	if w := request(http.MethodPost, "/templates/push", writerSecret); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unsupported template push returned %d", w.Code)
	}
	rUpdate := httptest.NewRequest(http.MethodPut, "/templates/receipt", strings.NewReader(`{"TextBody":"Updated {{name}}"}`))
	rUpdate.RemoteAddr = "127.0.0.1:1234"
	rUpdate.Header.Set("Content-Type", "application/json")
	rUpdate.Header.Set("X-Postmark-Server-Token", writerSecret)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, rUpdate)
	if w.Code != http.StatusOK {
		t.Fatalf("update route returned %d: %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, fmt.Sprintf("/templates/%d", created.TemplateID), viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Updated {{name}}") {
		t.Fatalf("updated template read returned %d", w.Code)
	}
	if w := request(http.MethodDelete, fmt.Sprintf("/templates/%d", created.TemplateID), writerSecret); w.Code != http.StatusOK {
		t.Fatalf("delete route returned %d: %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, fmt.Sprintf("/templates/%d", created.TemplateID), viewer); w.Code != http.StatusNotFound {
		t.Fatalf("deleted template read returned %d", w.Code)
	}
	preview := `{"Subject":"Hi {{name}}","TextBody":"Team {{team.name}}","HtmlBody":"<p>{{name}}</p>","TestRenderModel":{"name":"<علي>"}}`
	r := httptest.NewRequest(http.MethodPost, "/templates/validate", strings.NewReader(preview))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Postmark-Server-Token", viewer)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	var validation struct {
		AllContentIsValid      bool
		Subject                struct{ RenderedContent string }
		HtmlBody               struct{ RenderedContent string }
		SuggestedTemplateModel struct {
			Name string
			Team struct{ Name string }
		}
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &validation) != nil || !validation.AllContentIsValid || validation.Subject.RenderedContent != "Hi <علي>" || validation.HtmlBody.RenderedContent != "<p>&lt;علي&gt;</p>" || validation.SuggestedTemplateModel.Team.Name != "name_Value" {
		t.Fatalf("validation route returned %d or wrong preview: %s", w.Code, w.Body.String())
	}
}
