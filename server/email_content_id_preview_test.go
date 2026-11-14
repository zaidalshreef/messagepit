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
	"github.com/coreydaley/messagepit/internal/postmark"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCapturedBareContentIDPreviewIsScopedAndSniffed(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "content-id-preview.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic preview")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "https://id.example", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var environments []string
	for i := 0; i < 2; i++ {
		project, err := storage.CreateProject(ctx, group.ID, []string{"First", "Second"}[i])
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("fixture environment missing")
		}
		environments = append(environments, envs[0].ID)
	}
	_, writer, err := storage.IssueServiceToken(ctx, environments[0], "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"From":"sender@example.test","To":"to@example.test","TextBody":"Synthetic","HtmlBody":"<img src=\"cid:bare-id\">","Attachments":[{"Name":"spoof.png","Content":"PHN2ZyBvbmxvYWQ9YWxlcnQoMSk+PC9zdmc+","ContentType":"image/png","ContentID":"bare-id"}]}`
	r := httptest.NewRequest(http.MethodPost, "/email", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Postmark-Server-Token", writer)
	w := httptest.NewRecorder()
	postmark.CreateMessage(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("capture returned %d", w.Code)
	}
	items, err := storage.ListEnvironmentMessages(environments[0], 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatal("capture missing")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || len(message.Attachments) != 1 || message.Attachments[0].ContentID != "bare-id" {
		t.Fatal("bare content ID missing")
	}
	request := func(environment string) *httptest.ResponseRecorder {
		path := "/api/v1/environments/" + environment + "/messages/" + items[0].ID + "/part/" + message.Attachments[0].PartID + "/preview"
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: viewer}))
		w := httptest.NewRecorder()
		apiRoutes().ServeHTTP(w, r)
		return w
	}
	if w := request(environments[0]); w.Code != http.StatusUnsupportedMediaType || strings.Contains(w.Body.String(), "<svg") {
		t.Fatalf("spoofed image returned %d", w.Code)
	}
	if w := request(environments[1]); w.Code != http.StatusNotFound {
		t.Fatalf("cross-environment preview returned %d", w.Code)
	}
}
