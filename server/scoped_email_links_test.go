package server

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestScopedEmailAddressesAreReadOnlyAndScoped(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-links.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	var requests atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Email links")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://identity.example.test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var envs []string
	for index, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("synthetic project has no environment")
		}
		envs = append(envs, environments[0].ID)
	}
	store := func(env, body string) string {
		t.Helper()
		message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: synthetic\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + body)
		id, err := storage.StoreInEnvironment(ctx, env, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	address := receiver.URL + "/synthetic?token=example"
	first := store(envs[0], fmt.Sprintf(`<a href="%s">Test</a>`, address))
	second := store(envs[1], `<a href="https://other.example.test/private">Other</a>`)
	request := func(path, subject string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		w := httptest.NewRecorder()
		apiRoutes().ServeHTTP(w, r)
		return w
	}
	base := "/api/v1/environments/" + envs[0] + "/messages/"
	response := request(base+first+"/links", viewer)
	var result struct {
		Links     []string `json:"links"`
		Truncated bool     `json:"truncated"`
	}
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &result) != nil || len(result.Links) != 1 || result.Links[0] != address || result.Truncated {
		t.Fatalf("authorized extraction returned unexpected response: status %d", response.Code)
	}
	if requests.Load() != 0 {
		t.Fatal("address extraction contacted the synthetic receiver")
	}
	large := store(envs[0], `<a href="https://example.test/large">Large</a>`+strings.Repeat("x", 1<<20))
	response = request(base+large+"/links", viewer)
	result = struct {
		Links     []string `json:"links"`
		Truncated bool     `json:"truncated"`
	}{}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.Truncated {
		t.Fatalf("oversize source did not report an incomplete scan: status %d", response.Code)
	}
	for _, tc := range []struct{ name, path, subject string }{
		{"other record", base + second + "/links", viewer},
		{"wrong environment", "/api/v1/environments/" + envs[1] + "/messages/" + first + "/links", viewer},
		{"ungranted viewer", base + first + "/links", "outsider"},
		{"missing", base + "missing/links", viewer},
		{"latest shortcut", base + "latest/links", viewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(tc.path, tc.subject)
			if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), address) || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("denied extraction returned HTTP %d", w.Code)
			}
		})
	}
}
