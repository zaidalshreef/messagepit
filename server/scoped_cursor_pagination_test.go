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

// Cursor pages remain anchored when newer captures arrive or an already seen
// capture is deleted. Each request still enforces the selected environment.
func TestScopedCaptureCursorPaginationDuringChanges(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Cursor fixtures")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", subject); err != nil {
			t.Fatal(err)
		}
	}
	router := apiRoutes()
	type page struct {
		Messages []struct{ ID string } `json:"messages"`
		Next     string                `json:"next_cursor"`
		Total    *int                  `json:"total"`
	}
	for _, channel := range []struct{ path, kind string }{{"messages", "email"}, {"sms", "sms"}, {"webhooks", "webhook"}} {
		for _, search := range []bool{false, true} {
			for _, change := range []string{"insert", "delete"} {
				t.Run(fmt.Sprintf("%s/search=%t/%s", channel.path, search, change), func(t *testing.T) {
					project, err := storage.CreateProject(ctx, group.ID, t.Name())
					if err != nil {
						t.Fatal(err)
					}
					if err := storage.GrantProjectRole(ctx, project.ID, "test-issuer", "alice", access.Viewer); err != nil {
						t.Fatal(err)
					}
					environments, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(environments) != 1 {
						t.Fatal("fixture environment unavailable")
					}
					environment := environments[0].ID
					store := func() string {
						t.Helper()
						var id string
						var err error
						switch channel.kind {
						case "email":
							message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: cursor-marker\r\n\r\ncursor-marker")
							id, err = storage.StoreInEnvironment(ctx, environment, &message, nil)
						case "sms":
							id, err = storage.StoreSMSInEnvironment(ctx, environment, "a", "b", "cursor-marker", "", "")
						case "webhook":
							id, err = storage.StoreWebhookInEnvironment(ctx, environment, "POST", "/cursor-marker", "", nil, []byte("cursor-marker"), "text/plain", "")
						}
						if err != nil {
							t.Fatal(err)
						}
						return id
					}
					original := make(map[string]bool)
					for range 7 {
						original[store()] = true
					}
					request := func(values url.Values, subject string) *httptest.ResponseRecorder {
						t.Helper()
						path := "/api/v1/environments/" + environment + "/" + channel.path + "?" + values.Encode()
						r := httptest.NewRequest(http.MethodGet, path, nil)
						r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: subject}))
						w := httptest.NewRecorder()
						router.ServeHTTP(w, r)
						return w
					}
					params := url.Values{"cursor": {""}, "limit": {"2"}}
					if search {
						params.Set("query", "cursor-marker")
					}
					read := func(cursor string) page {
						t.Helper()
						params.Set("cursor", cursor)
						w := request(params, "alice")
						var p page
						if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &p) != nil {
							t.Fatalf("cursor page returned %d", w.Code)
						}
						return p
					}
					first := read("")
					if len(first.Messages) != 2 || first.Next == "" || search && (first.Total == nil || *first.Total != 7) || !search && first.Total != nil {
						t.Fatalf("first page has %d records, cursor=%q, total=%v", len(first.Messages), first.Next, first.Total)
					}
					if denied := request(params, "bob"); denied.Code != http.StatusNotFound {
						t.Fatalf("ungranted cursor request returned %d", denied.Code)
					}
					wrongScope := url.Values{"cursor": {first.Next}, "limit": {"2"}, "query": {"different"}}
					if w := request(wrongScope, "alice"); w.Code != http.StatusBadRequest {
						t.Fatalf("cursor with a different search returned %d", w.Code)
					}
					seen := map[string]bool{}
					for _, message := range first.Messages {
						seen[message.ID] = true
					}
					var inserted string
					if change == "insert" {
						time.Sleep(3 * time.Millisecond)
						inserted = store()
					} else if err := storage.DeleteEnvironmentRecord(ctx, channel.kind, first.Messages[len(first.Messages)-1].ID, environment); err != nil {
						t.Fatal(err)
					}
					cursor := first.Next
					for index := 0; cursor != "" && index < 10; index++ {
						p := read(cursor)
						for _, message := range p.Messages {
							if seen[message.ID] || !original[message.ID] {
								t.Fatalf("repeated or newly inserted record %q", message.ID)
							}
							seen[message.ID] = true
						}
						cursor = p.Next
					}
					if cursor != "" || len(seen) != len(original) || inserted != "" && seen[inserted] {
						t.Fatalf("pagination lost or duplicated captures: got %d of %d", len(seen), len(original))
					}
					for _, invalid := range []string{"!", strings.Repeat("a", 1024)} {
						params.Set("cursor", invalid)
						if w := request(params, "alice"); w.Code != http.StatusBadRequest {
							t.Fatalf("invalid cursor returned %d", w.Code)
						}
					}
					for _, invalidLimit := range []string{"0", "101", "-1", "not-a-number"} {
						params.Set("cursor", "")
						params.Set("limit", invalidLimit)
						if w := request(params, "alice"); w.Code != http.StatusBadRequest {
							t.Fatalf("invalid cursor limit returned %d", w.Code)
						}
					}
					params.Set("limit", "2")
					params.Add("cursor", "")
					if w := request(params, "alice"); w.Code != http.StatusBadRequest {
						t.Fatalf("duplicate cursor returned %d", w.Code)
					}
					params.Set("cursor", "")
					params.Set("start", "1")
					if w := request(params, "alice"); w.Code != http.StatusBadRequest {
						t.Fatalf("mixed pagination modes returned %d", w.Code)
					}
					params.Del("start")
					params.Set("before", "2026-01-01")
					if w := request(params, "alice"); w.Code != http.StatusBadRequest {
						t.Fatalf("cursor with before returned %d", w.Code)
					}
					params.Del("before")
					params.Set("start", "1")
					params.Del("cursor")
					if w := request(params, "alice"); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"next_cursor"`) {
						t.Fatalf("legacy offset pagination changed: %d", w.Code)
					}
				})
			}
		}
	}
}

func TestCombinedSearchCursorsContinueEachChannel(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Combined cursor fixtures")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Visible project")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, "test-issuer", "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("fixture environment unavailable")
	}
	env := envs[0].ID
	stores := map[string]func() (string, error){
		"messages": func() (string, error) {
			message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: cursor-marker\r\n\r\ncursor-marker")
			return storage.StoreInEnvironment(ctx, env, &message, nil)
		},
		"sms": func() (string, error) {
			return storage.StoreSMSInEnvironment(ctx, env, "a", "b", "cursor-marker", "", "")
		},
		"webhooks": func() (string, error) {
			return storage.StoreWebhookInEnvironment(ctx, env, "POST", "/cursor-marker", "", nil, []byte("cursor-marker"), "text/plain", "")
		},
	}
	for _, store := range stores {
		for range 23 {
			if _, err := store(); err != nil {
				t.Fatal(err)
			}
		}
	}
	router := apiRoutes()
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+path, nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: "alice"}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	type matches struct {
		Messages []struct{ ID string } `json:"messages"`
		Total    int                   `json:"total"`
		Next     string                `json:"next_cursor"`
	}
	var combined struct{ Email, SMS, Webhooks matches }
	w := request("/search?query=cursor-marker")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &combined) != nil {
		t.Fatalf("combined search returned %d", w.Code)
	}
	for path, first := range map[string]matches{"messages": combined.Email, "sms": combined.SMS, "webhooks": combined.Webhooks} {
		if first.Total != 23 || len(first.Messages) != 20 || first.Next == "" {
			t.Fatalf("%s first page incomplete", path)
		}
		seen := make(map[string]bool)
		for _, message := range first.Messages {
			seen[message.ID] = true
		}
		time.Sleep(3 * time.Millisecond)
		newID, err := stores[path]()
		if err != nil {
			t.Fatal(err)
		}
		values := url.Values{"query": {"cursor-marker"}, "cursor": {first.Next}, "limit": {"20"}}
		w := request("/" + path + "?" + values.Encode())
		var rest matches
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &rest) != nil || rest.Total != 24 || len(rest.Messages) != 3 || rest.Next != "" {
			t.Fatalf("%s continuation returned %d with %d records and total %d", path, w.Code, len(rest.Messages), rest.Total)
		}
		for _, message := range rest.Messages {
			if seen[message.ID] || message.ID == newID {
				t.Fatalf("%s continuation repeated or included a new record", path)
			}
			seen[message.ID] = true
		}
		if len(seen) != 23 {
			t.Fatalf("%s continuation lost records", path)
		}
	}
}
