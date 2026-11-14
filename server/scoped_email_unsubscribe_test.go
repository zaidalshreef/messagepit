package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedEmailUnsubscribeSummary(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldLocal, oldOpen := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldRoot, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "unsubscribe.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "unsubscribe-viewer", "synthetic-test-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, "unsubscribe-viewer", "synthetic-test-password")
	if err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Synthetic unsubscribe")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	var envs []string
	var firstProject string
	for i := 0; i < 2; i++ {
		project, err := storage.CreateProject(ctx, group.ID, []string{"First", "Second"}[i])
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstProject = project.ID
			if err := storage.GrantProjectRole(ctx, project.ID, principal.Issuer, principal.Subject, access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("missing environment")
		}
		envs = append(envs, environments[0].ID)
	}
	var requests atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); w.WriteHeader(http.StatusNoContent) }))
	defer receiver.Close()
	link := receiver.URL + "/unsubscribe?synthetic=1"
	store := func(environment, header string) string {
		t.Helper()
		body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n" + header + "\r\nBody")
		id, err := storage.StoreInEnvironment(ctx, environment, &body, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	good := store(envs[0], "List-Unsubscribe: <"+link+">\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n")
	bad := store(envs[0], "List-Unsubscribe: invalid-value\r\n")
	other := store(envs[1], "List-Unsubscribe: <"+link+">\r\n")
	request := func(environment, id string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environment+"/messages/"+id, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), principal))
		w := httptest.NewRecorder()
		apiRoutes().ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		id        string
		wantError bool
	}{{good, false}, {bad, true}} {
		w := request(envs[0], tc.id)
		var result struct{ ListUnsubscribe storage.ListUnsubscribe }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK {
			t.Fatalf("detail status=%d err=%v", w.Code, err)
		}
		if (result.ListUnsubscribe.Errors != "") != tc.wantError {
			t.Fatal("parser state missing")
		}
		if !tc.wantError && (len(result.ListUnsubscribe.Links) != 1 || result.ListUnsubscribe.Links[0] != link || result.ListUnsubscribe.HeaderPost != "List-Unsubscribe=One-Click") {
			t.Fatal("unsubscribe details missing")
		}
	}
	for _, tc := range []struct{ environment, id string }{{envs[0], other}, {envs[1], good}, {envs[1], other}} {
		w := request(tc.environment, tc.id)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), link) {
			t.Fatalf("scope denial returned %d", w.Code)
		}
	}
	if err := storage.RevokeProjectRole(ctx, firstProject, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	if w := request(envs[0], good); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), link) {
		t.Fatal("revoked viewer could read the header")
	}
	if requests.Load() != 0 {
		t.Fatal("inspecting the header contacted its destination")
	}
}
