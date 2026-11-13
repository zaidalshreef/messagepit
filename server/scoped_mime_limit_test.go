package server

import (
	"bytes"
	"context"
	"database/sql"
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

func TestExcessMIMEPartCaptureCanBeDownloadedOnlyByAuthorizedViewer(t *testing.T) {
	oldDB, oldTenant, oldRoot, oldLocal, oldOpen, oldMax, oldCompression := config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression = oldDB, oldTenant, oldRoot, oldLocal, oldOpen, oldMax, oldCompression
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "old-multipart.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace, config.Compression = "", "/", false, true, 0
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic group")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, viewer = "synthetic-local-test", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, viewer); err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"first", "second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.GrantProjectRole(ctx, project.ID, issuer, viewer, access.Viewer); err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatalf("environment: %v", err)
		}
		environments = append(environments, items[0].ID)
	}
	normal := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: synthetic old capture\r\n\r\nbody")
	id, err := storage.StoreInEnvironment(ctx, environments[0], &normal, nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("From: sender@example.test\r\nSubject: synthetic old capture\r\nContent-Type: multipart/mixed; boundary=B\r\n\r\n")
	for i := 0; i < 1001; i++ {
		b.WriteString("--B\r\nContent-Type: text/plain\r\n\r\nprivate-synthetic-body\r\n")
	}
	b.WriteString("--B--\r\n")
	raw := []byte(b.String())
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`UPDATE mailbox_data SET Email = ?, Compressed = 0 WHERE ID = ?`, raw, id); err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(environment, subject, suffix string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environment+"/messages/"+id+suffix, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	response := request(environments[0], viewer, "")
	if response.Code != http.StatusUnprocessableEntity || strings.Contains(response.Body.String(), "private-synthetic-body") {
		t.Errorf("authorized inspection returned HTTP %d or exposed message content", response.Code)
	}
	response = request(environments[0], viewer, "/raw?dl=1")
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), raw) || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("authorized raw download did not preserve the original email")
	}
	for _, tc := range []struct{ environment, subject string }{{environments[0], "ungranted"}, {environments[1], viewer}} {
		for _, suffix := range []string{"", "/raw?dl=1"} {
			response = request(tc.environment, tc.subject, suffix)
			if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "private-synthetic-body") {
				t.Error("ungranted or cross-environment request exposed a capture")
			}
		}
	}
}
