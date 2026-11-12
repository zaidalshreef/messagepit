package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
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

func TestWebhookBodyDownloadPreservesBytesAndScope(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "webhook-body.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Webhook body")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://identity.example.test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
			t.Fatal(err)
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("synthetic project has no environment")
		}
		envs = append(envs, environments[0].ID)
	}
	binary := []byte{0xff, 0x00, 0x80, '<', 's', 'c', 'r', 'i', 'p', 't', '>', 0xfe}
	store := func(env string, body []byte) string {
		t.Helper()
		id, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/synthetic", "", nil, body, "text/html", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := store(envs[0], binary)
	second := store(envs[1], []byte("other-project"))
	text := store(envs[0], []byte("مرحبا synthetic"))
	empty := store(envs[0], nil)
	standalone, err := storage.StoreWebhook("POST", "/standalone", "", nil, binary, "text/html", "")
	if err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(path, subject string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request = request.WithContext(websession.WithPrincipal(request.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	base := "/api/v1/environments/" + envs[0] + "/webhooks/"
	for _, route := range []struct {
		name, path string
		want       []byte
	}{
		{"scoped binary", base + first + "/body", binary},
		{"scoped empty", base + empty + "/body", nil},
		{"standalone binary", "/api/v1/webhook/" + standalone + "/body", binary},
	} {
		t.Run(route.name, func(t *testing.T) {
			response := request(route.path, viewer)
			disposition, parameters, err := mime.ParseMediaType(response.Header().Get("Content-Disposition"))
			if response.Code != http.StatusOK || err != nil || disposition != "attachment" || parameters["filename"] != "webhook-body.bin" || response.Header().Get("Content-Type") != "application/octet-stream" || response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") || !bytes.Equal(response.Body.Bytes(), route.want) {
				t.Fatalf("download status or content headers incorrect: status=%d", response.Code)
			}
		})
	}
	for _, tc := range []struct{ name, path, subject string }{
		{"other record", base + second + "/body", viewer},
		{"wrong environment", "/api/v1/environments/" + envs[1] + "/webhooks/" + first + "/body", viewer},
		{"ungranted viewer", base + first + "/body", "outsider"},
		{"missing", base + "missing/body", viewer},
		{"latest shortcut", base + "latest/body", viewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := request(tc.path, tc.subject)
			if response.Code != http.StatusNotFound || bytes.Contains(response.Body.Bytes(), binary) || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("denied download returned HTTP %d", response.Code)
			}
		})
	}
	for _, tc := range []struct {
		id   string
		want bool
	}{{first, false}, {text, true}, {empty, true}} {
		response := request(base+tc.id, viewer)
		var detail struct{ BodyIsUTF8 *bool }
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &detail) != nil || detail.BodyIsUTF8 == nil || *detail.BodyIsUTF8 != tc.want {
			t.Fatalf("UTF-8 status missing or incorrect for detail: status=%d", response.Code)
		}
	}
	for _, path := range []string{strings.TrimSuffix(base, "/"), strings.TrimSuffix(base, "/") + "?query=synthetic"} {
		response := request(path, viewer)
		var listing struct {
			Messages []struct {
				ID            string
				SnippetIsUTF8 *bool
			} `json:"messages"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &listing) != nil {
			t.Fatalf("webhook listing returned HTTP %d", response.Code)
		}
		want := map[string]bool{first: false, text: true, empty: true}
		for _, item := range listing.Messages {
			value, exists := want[item.ID]
			if !exists || item.SnippetIsUTF8 == nil || *item.SnippetIsUTF8 != value {
				t.Fatal("webhook listing omitted or misreported snippet encoding")
			}
			delete(want, item.ID)
		}
		if len(want) != 0 {
			t.Fatal("webhook listing omitted an authorized record")
		}
	}
}
