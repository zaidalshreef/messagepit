package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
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

func TestEnvironmentEmailSuppressions(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "suppressions.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic recipients")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("environment missing")
		}
		environments = append(environments, items[0].ID)
	}
	issue := func(environment string, role access.Role) storage.ServiceToken {
		t.Helper()
		token, _, err := storage.IssueServiceToken(ctx, environment, "synthetic", role, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	writer, writerSecret, err := storage.IssueServiceToken(ctx, environments[0], "synthetic writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	viewer := issue(environments[0], access.Viewer)
	other := issue(environments[1], access.Developer)
	router := apiRoutes()
	request := func(method, environment, body string, token storage.ServiceToken) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/environments/"+environment+"/email-suppressions", strings.NewReader(body))
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	list := func(token storage.ServiceToken, environment string) []storage.EmailSuppression {
		t.Helper()
		w := request(http.MethodGet, environment, "", token)
		var response struct {
			Suppressions []storage.EmailSuppression `json:"suppressions"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Suppressions == nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("list failed: %d %s", w.Code, w.Body.String())
		}
		return response.Suppressions
	}
	if items := list(viewer, environments[0]); len(items) != 0 {
		t.Fatalf("unexpected initial recipients: %v", items)
	}
	valid := `{"email":"test@example.test"}`
	if w := request(http.MethodPost, environments[0], valid, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer modified list: %d", w.Code)
	}
	for _, invalid := range []string{`{}`, `{"email":null}`, `{"email":"invalid"}`, `{"email":"test@example.test","email":"other@example.test"}`, `{"email":"test@example.test","extra":true}`} {
		if w := request(http.MethodPost, environments[0], invalid, writer); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid request returned %d", w.Code)
		}
	}
	if w := request(http.MethodPost, environments[0], valid, writer); w.Code != http.StatusNoContent {
		t.Fatalf("add returned %d: %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, environments[0], valid, writer); w.Code != http.StatusNoContent {
		t.Fatalf("duplicate add returned %d", w.Code)
	}
	if items := list(viewer, environments[0]); len(items) != 1 || items[0].Email != "test@example.test" {
		t.Fatalf("unexpected recipients: %v", items)
	}
	if items := list(other, environments[1]); len(items) != 0 {
		t.Fatal("recipient list crossed environments")
	}
	if w := request(http.MethodGet, environments[0], "", other); w.Code != http.StatusNotFound {
		t.Fatalf("cross-environment read returned %d", w.Code)
	}
	compatible := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Postmark-Server-Token", writerSecret)
		w := httptest.NewRecorder()
		emailCaptureRoutes().ServeHTTP(w, r)
		return w
	}
	if w := compatible(http.MethodGet, "/message-streams/outbound/suppressions/dump", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "test@example.test") {
		t.Fatalf("compatible client could not see the workspace list: %d %s", w.Code, w.Body.String())
	}
	message := `{"From":"sender@example.test","To":"test@example.test","TextBody":"Synthetic"}`
	if w := compatible(http.MethodPost, "/email", message); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `"ErrorCode":406`) || storage.CountTotal() != 0 {
		t.Fatalf("workspace suppression did not block the local send: %d %s", w.Code, w.Body.String())
	}
	multipartSend := func() *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for name, value := range map[string]string{"from": "sender@example.test", "to": "test@example.test", "subject": "Synthetic", "text": "Synthetic"} {
			if err := form.WriteField(name, value); err != nil {
				t.Fatal(err)
			}
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", &body)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.SetBasicAuth("api", writerSecret)
		w := httptest.NewRecorder()
		emailCaptureRoutes().ServeHTTP(w, r)
		return w
	}
	if w := multipartSend(); w.Code != http.StatusUnprocessableEntity || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || storage.CountTotal() != 0 {
		t.Fatalf("workspace suppression did not block the multipart send: %d %s", w.Code, w.Body.String())
	}
	personalizedSend := func() *httptest.ResponseRecorder {
		t.Helper()
		body := `{"from":{"email":"sender@example.test"},"subject":"Synthetic","personalizations":[{"to":[{"email":"test@example.test"}]}],"content":[{"type":"text/plain","value":"Synthetic"}]}`
		r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+writerSecret)
		w := httptest.NewRecorder()
		emailCaptureRoutes().ServeHTTP(w, r)
		return w
	}
	if w := personalizedSend(); w.Code != http.StatusUnprocessableEntity || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || storage.CountTotal() != 0 {
		t.Fatalf("workspace suppression did not block the personalized send: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodDelete, environments[0], valid, viewer); w.Code != http.StatusNotFound {
		t.Fatalf("viewer deleted recipient: %d", w.Code)
	}
	if w := request(http.MethodDelete, environments[0], valid, writer); w.Code != http.StatusNoContent {
		t.Fatalf("delete returned %d", w.Code)
	}
	if items := list(viewer, environments[0]); len(items) != 0 {
		t.Fatal("deleted recipient remained")
	}
	if w := compatible(http.MethodPost, "/email", message); w.Code != http.StatusOK || storage.CountTotal() != 1 {
		t.Fatalf("local send did not recover after removal: %d %s", w.Code, w.Body.String())
	}
	if w := multipartSend(); w.Code != http.StatusOK || storage.CountTotal() != 2 {
		t.Fatalf("multipart send did not recover after removal: %d %s", w.Code, w.Body.String())
	}
	if w := personalizedSend(); w.Code != http.StatusAccepted || storage.CountTotal() != 3 {
		t.Fatalf("personalized send did not recover after removal: %d %s", w.Code, w.Body.String())
	}
	if err := storage.RevokeServiceToken(ctx, environments[0], writer.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodPost, environments[0], valid, writer); w.Code != http.StatusNotFound {
		t.Fatalf("revoked writer modified list: %d", w.Code)
	}
}
