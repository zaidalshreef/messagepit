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

func TestEnvironmentEmailTemplateWorkflow(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "templates.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic templates")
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
	issue := func(environment string, role access.Role) storage.ServiceToken {
		t.Helper()
		token, _, err := storage.IssueServiceToken(ctx, environment, "synthetic", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	writer, viewer, other := issue(envs[0], access.Developer), issue(envs[0], access.Viewer), issue(envs[1], access.Developer)
	router := apiRoutes()
	api := func(method, environment, suffix, body string, token storage.ServiceToken) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/environments/"+environment+"/email-templates"+suffix, strings.NewReader(body))
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	input := `{"name":"Welcome","subject":"Hello {{name}}","text":"Text for {{name}}","html":"<p>{{name}}</p>"}`
	if w := api(http.MethodPost, envs[0], "", input, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer created a template: %d", w.Code)
	}
	w := api(http.MethodPost, envs[0], "", input, writer)
	var created struct {
		Template struct {
			ID       string `json:"id"`
			Revision int    `json:"revision"`
		} `json:"template"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || !strings.HasPrefix(created.Template.ID, "d-") || created.Template.Revision != 1 {
		t.Fatalf("create returned %d: %s", w.Code, w.Body.String())
	}
	id := created.Template.ID
	loopInput := `{"name":"Items","subject":"Receipt","text":"Items {{#each items}}[{{@index}}={{this.name}}]{{else}}No items{{/each}}","html":"{{#each items}}<b>{{@index}}={{this.name}}</b>{{else}}<p>No items</p>{{/each}}"}`
	if w := api(http.MethodPost, envs[0], "", loopInput, viewer); w.Code != http.StatusNotFound {
		t.Fatal("viewer created a loop template")
	}
	w = api(http.MethodPost, envs[0], "", loopInput, writer)
	var loopTemplate struct {
		Template struct{ ID string }
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &loopTemplate) != nil || loopTemplate.Template.ID == "" {
		t.Fatalf("loop template creation returned %d", w.Code)
	}
	loopPreview := "/" + loopTemplate.Template.ID + "/preview"
	if w := api(http.MethodPost, envs[0], loopPreview, `{"data":{"items":"invalid"}}`, viewer); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid loop preview returned %d", w.Code)
	}
	w = api(http.MethodPost, envs[0], loopPreview, `{"data":{"items":[{"name":"<علي>"},{"name":"tea"}]}}`, viewer)
	var loopResult struct {
		Rendered struct{ Text, HTML string }
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &loopResult) != nil || loopResult.Rendered.Text != "Items [0=<علي>][1=tea]" || loopResult.Rendered.HTML != "<b>0=&lt;علي&gt;</b><b>1=tea</b>" {
		t.Fatalf("loop preview did not recover: %d", w.Code)
	}
	w = api(http.MethodPost, envs[0], loopPreview, `{"data":{"items":[]}}`, viewer)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &loopResult) != nil || loopResult.Rendered.Text != "Items No items" || loopResult.Rendered.HTML != "<p>No items</p>" {
		t.Fatalf("empty loop preview returned %d: %s", w.Code, w.Body.String())
	}
	if w := api(http.MethodPost, envs[1], loopPreview, `{"data":{"items":["wrong"]}}`, other); w.Code != http.StatusNotFound {
		t.Fatal("loop preview crossed environments")
	}
	contextDraft := func(data string) string {
		return `{"template":{"name":"Draft","subject":"Receipt","text":"{{#with user}}Hello {{this.name}}{{else}}No user{{/with}}","html":"{{#with user}}<b>{{this.name}}</b>{{else}}<i>No user</i>{{/with}}"},"data":` + data + `}`
	}
	if w := api(http.MethodPost, envs[0], "/preview", contextDraft(`{"user":"wrong"}`), viewer); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid object preview returned %d", w.Code)
	}
	w = api(http.MethodPost, envs[0], "/preview", contextDraft(`{"user":{"name":"<علي>"}}`), viewer)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &loopResult) != nil || loopResult.Rendered.Text != "Hello <علي>" || loopResult.Rendered.HTML != "<b>&lt;علي&gt;</b>" {
		t.Fatalf("object preview did not recover: %d", w.Code)
	}
	if w := api(http.MethodPost, envs[1], "/preview", contextDraft(`{"user":{"name":"Other"}}`), viewer); w.Code != http.StatusNotFound {
		t.Fatal("object preview crossed environments")
	}
	if w := api(http.MethodGet, envs[0], "", "", viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), id) {
		t.Fatal("viewer could not list template")
	}
	if w := api(http.MethodGet, envs[1], "/"+id, "", other); w.Code != http.StatusNotFound {
		t.Fatal("template crossed environments")
	}
	if w := api(http.MethodGet, envs[0], "", "", other); w.Code != http.StatusNotFound {
		t.Fatal("other environment read templates")
	}
	if w := api(http.MethodPost, envs[0], "/preview", `{"template":{"name":"Draft","subject":"Hi {{name}}","text":"Draft {{name}}"},"data":{"name":"Test"}}`, viewer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Draft Test") {
		t.Fatalf("draft preview returned %d", w.Code)
	}
	w = api(http.MethodPost, envs[0], "/"+id+"/preview", `{"data":{"name":"<علي>"}}`, viewer)
	var preview struct {
		Rendered struct{ Subject, HTML string }
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &preview) != nil || preview.Rendered.Subject != "Hello <علي>" || preview.Rendered.HTML != "<p>&lt;علي&gt;</p>" {
		t.Fatalf("preview returned %d: %s", w.Code, w.Body.String())
	}
	for _, invalid := range []string{`{"data":{"name":"a","name":"b"}}`, `{"data":{"name":"bad\r\nBcc: x"}}`, `{"data":null}`, `{"data":{},"extra":true}`} {
		if w := api(http.MethodPost, envs[0], "/"+id+"/preview", invalid, viewer); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid preview returned %d", w.Code)
		}
	}
	update := `{"revision":1,"template":{"name":"Welcome updated","subject":"Hi {{name}}","text":"Updated","html":""}}`
	if w := api(http.MethodPut, envs[0], "/"+id, update, writer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"revision":2`) {
		t.Fatalf("update returned %d", w.Code)
	}
	if w := api(http.MethodPut, envs[0], "/"+id, update, writer); w.Code != http.StatusConflict {
		t.Fatalf("stale update returned %d", w.Code)
	}
	historyPath := "/" + id + "/revisions"
	w = api(http.MethodGet, envs[0], historyPath, "", viewer)
	var history struct {
		Revisions []struct {
			Revision int `json:"revision"`
		} `json:"revisions"`
	}
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &history) != nil || len(history.Revisions) != 2 || history.Revisions[0].Revision != 2 || history.Revisions[1].Revision != 1 || strings.Contains(w.Body.String(), "Text for") {
		t.Fatalf("history returned %d: %s", w.Code, w.Body.String())
	}
	w = api(http.MethodGet, envs[0], historyPath+"/1", "", viewer)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "Text for {{name}}") {
		t.Fatalf("historical version returned %d: %s", w.Code, w.Body.String())
	}
	for _, suffix := range []string{historyPath, historyPath + "/1"} {
		if w := api(http.MethodGet, envs[1], suffix, "", other); w.Code != http.StatusNotFound {
			t.Fatalf("history crossed environments: %d", w.Code)
		}
	}
	for _, version := range []string{"0", "01", "-1", "bad", "99999999999999999999999"} {
		if w := api(http.MethodGet, envs[0], historyPath+"/"+version, "", viewer); w.Code != http.StatusNotFound {
			t.Fatalf("invalid version %s returned %d", version, w.Code)
		}
	}
	restore := `{"revision":2,"template":{"name":"Welcome","subject":"Hello {{name}}","text":"Text for {{name}}","html":"<p>{{name}}</p>"}}`
	if w := api(http.MethodPut, envs[0], "/"+id, restore, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer restored template: %d", w.Code)
	}
	if w := api(http.MethodPut, envs[0], "/"+id, restore, writer); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"revision":3`) {
		t.Fatalf("restore returned %d: %s", w.Code, w.Body.String())
	}
	if w := api(http.MethodPut, envs[0], "/"+id, restore, writer); w.Code != http.StatusConflict {
		t.Fatalf("stale restore returned %d", w.Code)
	}
	if w := api(http.MethodDelete, envs[1], "/"+id, "", other); w.Code != http.StatusNotFound {
		t.Fatal("other environment deleted template")
	}
	if w := api(http.MethodDelete, envs[0], "/"+id, "", writer); w.Code != http.StatusNoContent {
		t.Fatalf("delete returned %d", w.Code)
	}
	if w := api(http.MethodGet, envs[0], "/"+id, "", viewer); w.Code != http.StatusNotFound {
		t.Fatal("deleted template remained visible")
	}
	if w := api(http.MethodGet, envs[0], historyPath+"/1", "", viewer); w.Code != http.StatusNotFound {
		t.Fatal("deleted history remained visible")
	}
}
