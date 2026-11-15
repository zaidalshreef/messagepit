package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEnvironmentLocalEmailCopy(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldOpen, oldLocal, oldMax := config.OpenWorkspace, config.LocalAuth, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.OpenWorkspace, config.LocalAuth, config.MaxMessages = oldOpen, oldLocal, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "email-copy.db"))
	config.TenantID, config.Webroot, config.OpenWorkspace, config.LocalAuth = "", "/", true, false
	setup()
	defer storage.Close()

	ctx := context.Background()
	raw := []byte("From: sender@example.test\r\nTo: original@example.test\r\nMessage-ID: <copy-fixture@example.test>\r\nSubject: Original\r\n\r\nPrivate content")
	id, err := storage.StoreInEnvironment(ctx, storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	original, err := storage.GetMessageRaw(id)
	if err != nil {
		t.Fatal(err)
	}
	viewer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	writer, _, err := storage.IssueServiceToken(ctx, storage.LegacyEnvironmentID, "developer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Other group")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Other project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("other environment missing")
	}
	open := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	service := func(token storage.ServiceToken) context.Context {
		return websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	}
	path := "/api/v1/environments/" + storage.LegacyEnvironmentID + "/messages/" + id + "/copies"
	router := apiRoutes()
	request := func(path, body string, actor context.Context) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(actor)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := `{"recipients":["New User <new@example.test>","new@example.test"]}`
	if w := request(path, body, service(viewer)); w.Code != http.StatusNotFound {
		t.Fatalf("viewer copied email: %d", w.Code)
	}
	other := strings.Replace(path, storage.LegacyEnvironmentID, environments[0].ID, 1)
	if w := request(other, body, open); w.Code != http.StatusNotFound {
		t.Fatalf("other environment copied email: %d", w.Code)
	}
	for _, invalid := range []string{`{}`, `{"recipients":[]}`, `{"recipients":["invalid"]}`, `{"recipients":[],"recipients":[]}`, `{"extra":true}`, body + ` {}`} {
		if w := request(path, invalid, open); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid copy request returned %d", w.Code)
		}
	}
	if w := request(path, strings.Repeat("x", (1<<20)+1), open); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request returned %d", w.Code)
	}
	if err := storage.RevokeServiceToken(ctx, storage.LegacyEnvironmentID, writer.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(path, body, service(writer)); w.Code != http.StatusNotFound {
		t.Fatalf("revoked developer copied email: %d", w.Code)
	}

	var previousID string
	for range 2 {
		w := request(path, body, open)
		var result struct {
			ID string `json:"id"`
		}
		if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" || result.ID == id || result.ID == previousID {
			t.Fatalf("copy response: %d %s", w.Code, w.Body.String())
		}
		previousID = result.ID
		copied, err := storage.GetMessageRaw(result.ID)
		if err != nil || !bytes.Equal(copied, original) {
			t.Fatal("copy did not preserve original MIME")
		}
		message, err := storage.ReadMessage(result.ID)
		if err != nil || !reflect.DeepEqual(message.LocalCopyRecipients, []string{"new@example.test"}) || message.MessageID != "copy-fixture@example.test" || len(message.To) != 1 || message.To[0].Address != "original@example.test" {
			t.Fatalf("copy envelope or original headers changed: %#v, %v", message, err)
		}
	}
}
