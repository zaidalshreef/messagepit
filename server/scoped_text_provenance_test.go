package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedEmailReportsWhenTextWasGeneratedFromHTML(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Text provenance")
	if err != nil {
		t.Fatal(err)
	}
	const issuer, subject = "https://id.example", "viewer"
	if err := storage.AddGroupMember(ctx, group.ID, issuer, subject); err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Text provenance")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, issuer, subject, access.Viewer); err != nil {
		t.Fatal(err)
	}
	environments, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("project fixture has no default environment")
	}
	const headers = "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic text\r\nMIME-Version: 1.0\r\n"
	cases := []struct {
		name, content, wantText string
		generated               bool
	}{
		{"HTML only", "Content-Type: text/html; charset=utf-8\r\n\r\n<p>HTML only</p>", "HTML only", true},
		{"text and HTML", "Content-Type: multipart/alternative; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nAuthored text\r\n--B\r\nContent-Type: text/html\r\n\r\n<p>HTML</p>\r\n--B--\r\n", "Authored text", false},
		{"text only", "Content-Type: text/plain; charset=utf-8\r\n\r\nOnly text", "Only text", false},
		{"empty text with HTML", "Content-Type: multipart/alternative; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\n\r\n--B\r\nContent-Type: text/html\r\n\r\n<p>HTML fallback</p>\r\n--B--\r\n", "HTML fallback", true},
	}
	router := apiRoutes()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(headers + tc.content)
			id, err := storage.StoreInEnvironment(ctx, environments[0].ID, &body, nil)
			if err != nil {
				t.Fatal(err)
			}
			path := "/api/v1/environments/" + environments[0].ID + "/messages/" + id
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: issuer, Subject: subject}))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			var result struct {
				Text            string
				TextIsGenerated *bool
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || result.TextIsGenerated == nil || *result.TextIsGenerated != tc.generated || !strings.Contains(result.Text, tc.wantText) {
				t.Fatalf("scoped text provenance: status=%d generated=%v err=%v", w.Code, result.TextIsGenerated, err)
			}
			outsider := httptest.NewRequest(http.MethodGet, path, nil)
			outsider = outsider.WithContext(websession.WithPrincipal(outsider.Context(), websession.Principal{Issuer: issuer, Subject: "outsider"}))
			denied := httptest.NewRecorder()
			router.ServeHTTP(denied, outsider)
			if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), tc.wantText) || strings.Contains(denied.Body.String(), "TextIsGenerated") {
				t.Fatalf("ungranted user received scoped email data: status=%d", denied.Code)
			}
			legacy := httptest.NewRecorder()
			router.ServeHTTP(legacy, httptest.NewRequest(http.MethodGet, "/api/v1/message/"+id, nil))
			var legacyResult map[string]json.RawMessage
			if err := json.Unmarshal(legacy.Body.Bytes(), &legacyResult); err != nil || legacy.Code != http.StatusOK {
				t.Fatalf("legacy message response: %d %v", legacy.Code, err)
			}
			if _, exists := legacyResult["TextIsGenerated"]; exists {
				t.Fatal("legacy message contract changed")
			}
		})
	}
}
