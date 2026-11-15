package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestStoredSourceCopyRoute(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldKey
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "source-copy-routes.db"))
	config.TenantID, config.LocalAuth, config.OpenWorkspace, config.SendGridAPIKey = "", false, false, ""
	setup()
	defer storage.Close()
	router := emailCaptureRoutes()
	post := func(path string, fields map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for name, value := range fields {
			if err := writer.WriteField(name, value); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, path, &body)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", writer.FormDataContentType())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	w := post("/v3/example.test/messages", map[string]string{"from": "sender@example.test", "to": "one@example.test", "subject": "Synthetic", "text": "Body"})
	if w.Code != http.StatusOK {
		t.Fatalf("capture route returned %d", w.Code)
	}
	r := httptest.NewRequest(http.MethodGet, "/v3/example.test/events", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	var page struct {
		Items []struct{ Storage struct{ Key string } } `json:"items"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].Storage.Key == "" {
		t.Fatalf("discovery route returned %d", w.Code)
	}
	w = post("/v3/domains/example.test/messages/"+page.Items[0].Storage.Key, map[string]string{"to": "two@example.test"})
	if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Capture-ID") == "" {
		t.Fatalf("copy route returned %d: %s", w.Code, w.Body.String())
	}
	if w := post("/v3/domains/other.test/messages/"+page.Items[0].Storage.Key, map[string]string{"to": "two@example.test"}); w.Code != http.StatusNotFound {
		t.Fatalf("wrong domain route returned %d", w.Code)
	}
}
