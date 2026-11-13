package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestStandaloneLiteralTagSearchAPIAndBulkActions(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "standalone-tag-search.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace = "", false, false
	setup()
	defer storage.Close()
	name := `  مرحبا "quoted" \ [tag]  `
	ids := []string{}
	for _, tag := range []string{name, "other"} {
		body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody")
		id, err := storage.StoreStandaloneEmailCapture(storage.EmailCapture{Body: body, Tags: []string{tag}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rawName, _ := json.Marshal(name)
	query := "tag-exact:" + string(rawName)
	router := apiRoutes()
	request := func(method, path string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	endpoint := "/api/v1/search?query=" + url.QueryEscape(query)
	w := request(http.MethodGet, endpoint, nil)
	var result struct {
		Messages []struct{ ID string }
		Count    int `json:"messages_count"`
		Unread   int `json:"messages_unread"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Count != 1 || result.Unread != 1 || len(result.Messages) != 1 || result.Messages[0].ID != ids[0] {
		t.Fatal("literal API search returned the wrong records")
	}
	read, _ := json.Marshal(map[string]any{"Read": true, "Search": query})
	if w := request(http.MethodPut, "/api/v1/messages", read); w.Code != http.StatusOK {
		t.Fatalf("bulk read returned %d", w.Code)
	}
	w = request(http.MethodGet, endpoint, nil)
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Unread != 0 || storage.CountUnread() != 1 {
		t.Fatal("literal API bulk read affected the wrong records")
	}
	invalid := "/api/v1/search?query=" + url.QueryEscape(`tag-exact:"unclosed`)
	if w := request(http.MethodDelete, invalid, nil); w.Code != http.StatusOK || storage.CountTotal() != 2 {
		t.Fatal("invalid literal API search deleted records")
	}
	if w := request(http.MethodDelete, endpoint, nil); w.Code != http.StatusOK || storage.CountTotal() != 1 {
		t.Fatal("literal API deletion affected the wrong records")
	}
	if _, err := storage.GetMessage(ids[1]); err != nil {
		t.Fatal("unrelated capture was deleted")
	}
}
