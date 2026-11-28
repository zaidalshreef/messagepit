package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// Sorted pages and search facets use the same environment access as search on every channel.
func TestScopedCaptureSortAndFacetsAPI(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Search API fixtures")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", subject); err != nil {
			t.Fatal(err)
		}
	}
	project, err := storage.CreateProject(ctx, group.ID, "Search API")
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
	var ids []string
	for index, size := range []int{400, 100, 250} {
		sender := []string{"Alice <alice@example.test>", "Bob <bob@example.test>", "Alice <alice@example.test>"}[index]
		message := []byte("From: " + sender + "\r\nTo: you@example.test\r\nSubject: api-sort\r\n\r\n" + strings.Repeat("x", size))
		id, err := storage.StoreInEnvironment(ctx, environment, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		time.Sleep(3 * time.Millisecond)
	}
	router := apiRoutes()
	request := func(path string, values url.Values, subject string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environment+"/"+path+"?"+values.Encode(), nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	pageIDs := func(path, sort string) []string {
		t.Helper()
		var got []string
		params := url.Values{"cursor": {""}, "limit": {"2"}, "sort": {sort}}
		for range 5 {
			w := request(path, params, "alice")
			var page struct {
				Messages []struct{ ID string } `json:"messages"`
				Next     string                `json:"next_cursor"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil {
				t.Fatalf("sort %q returned %d: %s", sort, w.Code, w.Body.String())
			}
			for _, message := range page.Messages {
				got = append(got, message.ID)
			}
			if page.Next == "" {
				return got
			}
			params.Set("cursor", page.Next)
		}
		t.Fatal("pagination did not finish")
		return nil
	}
	if got := pageIDs("messages", "oldest"); !reflect.DeepEqual(got, ids) {
		t.Errorf("oldest: got %v, want %v", got, ids)
	}
	if got := pageIDs("messages", "largest"); !reflect.DeepEqual(got, []string{ids[0], ids[2], ids[1]}) {
		t.Errorf("largest: got %v", got)
	}
	var smsIDs, hookIDs []string
	for _, body := range []string{"a longer SMS body", "short", "mid length"} {
		id, err := storage.StoreSMSInEnvironment(ctx, environment, "+966500000001", "+966511111111", body, "", "")
		if err != nil {
			t.Fatal(err)
		}
		smsIDs = append(smsIDs, id)
		hook, err := storage.StoreWebhookInEnvironment(ctx, environment, "POST", "/hooks", "", nil, []byte(body), "application/json", "")
		if err != nil {
			t.Fatal(err)
		}
		hookIDs = append(hookIDs, hook)
		time.Sleep(3 * time.Millisecond)
	}
	for path, want := range map[string][]string{"sms": smsIDs, "webhooks": hookIDs} {
		if got := pageIDs(path, "oldest"); !reflect.DeepEqual(got, want) {
			t.Errorf("%s oldest: got %v, want %v", path, got, want)
		}
		if got := pageIDs(path, "largest"); !reflect.DeepEqual(got, []string{want[0], want[2], want[1]}) {
			t.Errorf("%s largest: got %v", path, got)
		}
	}
	for _, test := range []struct {
		path   string
		values url.Values
	}{
		{"messages", url.Values{"cursor": {""}, "sort": {"random"}}},
		{"messages", url.Values{"cursor": {""}, "sort": {"oldest", "newest"}}},
		{"messages", url.Values{"sort": {"oldest"}}},
		{"sms", url.Values{"cursor": {""}, "sort": {"biggest"}}},
		{"webhooks", url.Values{"sort": {"largest"}}},
	} {
		if w := request(test.path, test.values, "alice"); w.Code != http.StatusBadRequest {
			t.Errorf("%s %v returned %d", test.path, test.values, w.Code)
		}
	}
	if w := request("messages", url.Values{"sort": {"newest"}}, "alice"); w.Code != http.StatusOK {
		t.Errorf("the default sort was rejected without a cursor: %d", w.Code)
	}

	w := request("messages/facets", url.Values{"query": {"api-sort"}, "timezone": {"UTC"}}, "alice")
	var facets storage.EmailFacets
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &facets) != nil {
		t.Fatalf("facets returned %d: %s", w.Code, w.Body.String())
	}
	if facets.Total != 3 || facets.Unread != 3 || len(facets.Senders) != 2 || facets.Senders[0].Address != "alice@example.test" || facets.Senders[0].Count != 2 {
		t.Errorf("unexpected facets: %+v", facets)
	}
	if w := request("messages/facets", url.Values{"query": {"from:bob"}}, "alice"); !strings.Contains(w.Body.String(), `"total":1`) {
		t.Errorf("facet query was not applied: %s", w.Body.String())
	}
	if w := request("messages/facets", nil, "bob"); w.Code != http.StatusNotFound {
		t.Errorf("ungranted facets request returned %d", w.Code)
	}
	if w := request("messages/facets", url.Values{"query": {strings.Repeat("x", 513)}}, "alice"); w.Code != http.StatusBadRequest {
		t.Errorf("oversized facet query returned %d", w.Code)
	}
	var smsFacets storage.SMSFacets
	if w := request("sms/facets", url.Values{"query": {"is:outbound"}}, "alice"); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &smsFacets) != nil ||
		smsFacets.Total != 3 || len(smsFacets.Senders) != 1 || smsFacets.Senders[0].Count != 3 {
		t.Errorf("SMS facets returned %d: %s", w.Code, w.Body.String())
	}
	var hookFacets storage.WebhookFacets
	if w := request("webhooks/facets", url.Values{"query": {"method:post"}}, "alice"); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &hookFacets) != nil ||
		hookFacets.Total != 3 || len(hookFacets.Methods) != 1 || hookFacets.Methods[0].Value != "POST" {
		t.Errorf("webhook facets returned %d: %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"sms/facets", "webhooks/facets"} {
		if w := request(path, nil, "bob"); w.Code != http.StatusNotFound {
			t.Errorf("ungranted %s request returned %d", path, w.Code)
		}
	}
}
