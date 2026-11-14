package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCorrelationIDPagesAreCompleteAndScoped(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "alice", "synthetic-test-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, "alice", "synthetic-test-password")
	if err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "Correlation pages")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	var environments []string
	for index := range 2 {
		project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", index))
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, "alice", access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("project environment: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	want := make(map[string]bool)
	for index := range 123 {
		var id, kind string
		switch index % 3 {
		case 0:
			kind = "messages"
			message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-MessagePit-Correlation-ID: paged-run\r\n\r\nBody")
			id, err = storage.StoreInEnvironment(ctx, environments[0], &message, nil)
		case 1:
			kind = "sms"
			id, err = storage.StoreSMSInEnvironment(ctx, environments[0], "sender", "recipient", "Synthetic", "", "paged-run")
		case 2:
			kind = "webhooks"
			id, err = storage.StoreWebhookInEnvironment(ctx, environments[0], "POST", "/synthetic", "", map[string][]string{storage.CorrelationHeader: {"paged-run"}}, []byte("body"), "text/plain", "")
		}
		if err != nil {
			t.Fatal(err)
		}
		want[kind+"/"+id] = true
	}
	if _, err := storage.StoreSMSInEnvironment(ctx, environments[1], "sender", "recipient", "other project", "", "paged-run"); err != nil {
		t.Fatal(err)
	}
	router := apiRoutes()
	request := func(environment, query string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environment+"/correlations/paged-run"+query, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), principal))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	legacy := request(environments[0], "")
	var legacyBody struct {
		Records    []storage.CorrelatedRecord `json:"records"`
		NextCursor string                     `json:"next_cursor"`
	}
	if err := json.Unmarshal(legacy.Body.Bytes(), &legacyBody); err != nil || legacy.Code != http.StatusOK || len(legacyBody.Records) != 100 {
		t.Fatal("legacy correlation response changed")
	}
	if legacyBody.NextCursor == "" {
		t.Fatal("default correlation response hides additional records")
	}
	defaultSeen := make(map[string]bool)
	for _, record := range legacyBody.Records {
		key := record.Kind + "/" + record.ID
		if !want[key] || defaultSeen[key] {
			t.Fatal("default page crossed scope or repeated a record")
		}
		defaultSeen[key] = true
	}
	defaultNext := request(environments[0], "?cursor="+url.QueryEscape(legacyBody.NextCursor))
	var defaultPage struct {
		Records    []storage.CorrelatedRecord `json:"records"`
		NextCursor string                     `json:"next_cursor"`
	}
	if err := json.Unmarshal(defaultNext.Body.Bytes(), &defaultPage); err != nil || defaultNext.Code != http.StatusOK || defaultPage.NextCursor != "" {
		t.Fatalf("default continuation failed: status=%d error=%v", defaultNext.Code, err)
	}
	for _, record := range defaultPage.Records {
		key := record.Kind + "/" + record.ID
		if !want[key] || defaultSeen[key] {
			t.Fatal("default continuation crossed scope or repeated a record")
		}
		defaultSeen[key] = true
	}
	if len(defaultSeen) != len(want) {
		t.Fatalf("default pagination returned %d of %d records", len(defaultSeen), len(want))
	}
	seen := make(map[string]bool)
	cursor := ""
	for pageNumber := 0; pageNumber < 10; pageNumber++ {
		query := "?limit=25"
		if cursor != "" {
			query += "&cursor=" + url.QueryEscape(cursor)
		}
		w := request(environments[0], query)
		var page struct {
			Records    []storage.CorrelatedRecord `json:"records"`
			NextCursor string                     `json:"next_cursor"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || len(page.Records) > 25 {
			t.Fatalf("invalid page: status=%d length=%d error=%v", w.Code, len(page.Records), err)
		}
		for _, record := range page.Records {
			key := record.Kind + "/" + record.ID
			if !want[key] || seen[key] {
				t.Fatal("page contained a duplicate or another environment's record")
			}
			seen[key] = true
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor || len(page.Records) == 0 {
			t.Fatal("pagination did not advance")
		}
		cursor = page.NextCursor
	}
	if len(seen) != len(want) {
		t.Fatalf("pagination returned %d of %d records", len(seen), len(want))
	}
	if w := request(environments[1], "?limit=25"); w.Code != http.StatusNotFound {
		t.Fatalf("ungranted environment returned %d", w.Code)
	}
	token, _, err := storage.IssueServiceToken(ctx, environments[0], "correlation viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: environments[0], Role: access.Viewer}
	for _, tc := range []struct {
		environment string
		want        int
	}{{environments[0], http.StatusOK}, {environments[1], http.StatusNotFound}} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+tc.environment+"/correlations/paged-run?limit=25", nil)
		r = r.WithContext(websession.WithServicePrincipal(r.Context(), service))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("scoped service page returned %d, want %d", w.Code, tc.want)
		}
	}
	for _, query := range []string{"?limit=0", "?limit=101", "?limit=-1", "?limit=abc", "?limit=1&limit=2", "?cursor=", "?cursor=!", "?cursor=a&cursor=b", "?cursor=" + strings.Repeat("a", 1024)} {
		if w := request(environments[0], query); w.Code != http.StatusBadRequest {
			t.Errorf("invalid pagination %q returned %d", query, w.Code)
		}
	}
}
