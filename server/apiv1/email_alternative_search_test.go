package apiv1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestAlternativeSearchThroughScopedAPIs(t *testing.T) {
	f := newVerificationFixture(t, "messages", "unrelated")
	ctx := context.Background()
	otherProject, err := storage.CreateProject(ctx, f.project.GroupID, "Another project")
	if err != nil {
		t.Fatal(err)
	}
	other, err := storage.ListProjectEnvironments(ctx, otherProject.ID)
	if err != nil || len(other) != 1 {
		t.Fatalf("other environment: %v", err)
	}
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Alternative search\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=alt\r\n\r\n" +
		"--alt\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nplainonly عربي\r\n" +
		"--alt\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>htmlonly</p>\r\n--alt--\r\n")
	id, err := storage.StoreInEnvironment(ctx, f.environment, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := storage.StoreInEnvironment(ctx, other[0].ID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(environment string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/?query=plainonly", nil)
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "messages"})
		return r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
	}
	response := httptest.NewRecorder()
	EnvironmentMessages(response, request(f.environment))
	var page struct {
		Messages []storage.MessageSummary `json:"messages"`
		Total    int                      `json:"total"`
	}
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Messages) != 1 || page.Messages[0].ID != id {
		t.Fatalf("scoped search returned status %d, total %d", response.Code, page.Total)
	}
	response = httptest.NewRecorder()
	EnvironmentSearch(response, request(f.environment))
	var combined struct {
		Email struct {
			Messages []storage.MessageSummary `json:"messages"`
			Total    int                      `json:"total"`
		} `json:"email"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &combined) != nil || combined.Email.Total != 1 || len(combined.Email.Messages) != 1 || combined.Email.Messages[0].ID != id || combined.Email.Messages[0].ID == foreign {
		t.Fatalf("combined search returned status %d, total %d", response.Code, combined.Email.Total)
	}
	response = httptest.NewRecorder()
	EnvironmentMessages(response, request(other[0].ID))
	if response.Code != http.StatusNotFound {
		t.Fatalf("another project search returned %d", response.Code)
	}
	if err := storage.RevokeProjectRole(ctx, f.project.ID, f.principal.Issuer, f.principal.Subject); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	EnvironmentSearch(response, request(f.environment))
	if response.Code != http.StatusNotFound {
		t.Fatalf("revoked search returned %d", response.Code)
	}
}
