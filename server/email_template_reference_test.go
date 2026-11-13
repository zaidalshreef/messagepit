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

func TestEmailTemplateReferences(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "template-references.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic references")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	var tokens []storage.ServiceToken
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		list, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(list) != 1 {
			t.Fatal("environment missing")
		}
		envs = append(envs, list[0].ID)
		token, _, err := storage.IssueServiceToken(ctx, list[0].ID, "synthetic", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
	}
	router := apiRoutes()
	api := func(method string, env int, suffix, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/environments/"+envs[env]+"/email-templates"+suffix, strings.NewReader(body))
		token := tokens[env]
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	create := `{"name":"Welcome","reference":"welcome-v1","subject":"Hello {{name}}","text":"Text"}`
	w := api(http.MethodPost, 0, "", create)
	var response struct {
		Template struct {
			ID        string `json:"id"`
			Reference string `json:"reference"`
			Revision  int    `json:"revision"`
		} `json:"template"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Template.Reference != "welcome-v1" {
		t.Fatalf("create reference returned %d: %s", w.Code, w.Body.String())
	}
	id := response.Template.ID
	if w := api(http.MethodPost, 0, "", create); w.Code != http.StatusConflict {
		t.Fatalf("duplicate reference returned %d", w.Code)
	}
	if w := api(http.MethodPost, 1, "", create); w.Code != http.StatusCreated {
		t.Fatalf("reference reused in another environment returned %d", w.Code)
	}
	oldClientUpdate := `{"revision":1,"template":{"name":"Old client","subject":"Hello","text":"Text"}}`
	w = api(http.MethodPut, 0, "/"+id, oldClientUpdate)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Template.Reference != "welcome-v1" || response.Template.Revision != 2 {
		t.Fatalf("omitting reference did not preserve it: %d %s", w.Code, w.Body.String())
	}
	clear := `{"revision":2,"template":{"name":"Cleared","reference":"","subject":"Hello","text":"Text"}}`
	if w := api(http.MethodPut, 0, "/"+id, clear); w.Code != http.StatusOK {
		t.Fatalf("clear reference returned %d", w.Code)
	}
	if w := api(http.MethodPost, 0, "", create); w.Code != http.StatusCreated {
		t.Fatalf("released reference could not be reused: %d", w.Code)
	}
	duplicateUpdate := `{"revision":3,"template":{"name":"Cleared","reference":"welcome-v1","subject":"Hello","text":"Text"}}`
	if w := api(http.MethodPut, 0, "/"+id, duplicateUpdate); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "reference already used") {
		t.Fatalf("duplicate update returned %d: %s", w.Code, w.Body.String())
	}
	if w := api(http.MethodGet, 0, "/"+id, ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Template.Reference != "" || response.Template.Revision != 3 {
		t.Fatalf("duplicate update changed the saved template: %d", w.Code)
	}
	for _, ref := range []string{"-invalid", "01", "0", "has space", "9223372036854775808"} {
		body, _ := json.Marshal(map[string]string{"name": "Invalid", "reference": ref, "subject": "Hello", "text": "Text"})
		if w := api(http.MethodPost, 0, "", string(body)); w.Code != http.StatusBadRequest {
			t.Errorf("invalid reference %q returned %d", ref, w.Code)
		}
	}
	if w := api(http.MethodPost, 0, "", `{"name":"Number","reference":"12345","subject":"Hello","text":"Text"}`); w.Code != http.StatusCreated {
		t.Fatalf("numeric reference returned %d", w.Code)
	}
	if w := api(http.MethodPost, 0, "", `{"name":"Case","reference":"Welcome-v1","subject":"Hello","text":"Text"}`); w.Code != http.StatusCreated {
		t.Fatalf("case-sensitive reference returned %d", w.Code)
	}
}
