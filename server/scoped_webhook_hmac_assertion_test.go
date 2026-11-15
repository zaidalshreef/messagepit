package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedWebhookHMACRoute(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldLocal, oldOpen := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldRoot, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-hmac.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic signature checks")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://identity.example.test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Allowed")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("missing environment")
	}
	const signature = "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/synthetic", "", map[string][]string{"X-Signature": {signature}}, []byte("Hello, World!"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	const base64Signature = "dXEH6g6yUJ/CESIczphLijdXC211hsIsRvQ3nIsEPhc="
	base64ID, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/synthetic", "", map[string][]string{"X-Signature": {base64Signature}}, []byte("Hello, World!"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	request := func(subject, record, payload string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+envs[0].ID+"/webhooks/"+record+"/assert-hmac", strings.NewReader(payload))
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		w := httptest.NewRecorder()
		apiRoutes().ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "Secret to Everybody") || strings.Contains(w.Body.String(), signature) || strings.Contains(w.Body.String(), base64Signature) {
			t.Fatal("private check values leaked")
		}
		return w
	}
	legacy := `{"header":"X-Signature","prefix":"sha256=","secret":"It's a Secret to Everybody"}`
	base64Request := `{"header":"X-Signature","encoding":"base64","secret":"It's a Secret to Everybody"}`
	if got := request(viewer, id, legacy); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"matched":true`) || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authorized route returned %d", got.Code)
	}
	if got := request(viewer, base64ID, base64Request); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"matched":true`) || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authorized base64 route returned %d", got.Code)
	}
	if got := request("outsider", base64ID, base64Request); got.Code != http.StatusNotFound {
		t.Fatalf("ungranted viewer received %d", got.Code)
	}
}
