package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestBulkDeleteRejectsInvalidBodiesWithoutDeleting(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"truncated object", `{"IDs":`},
		{"wrong ID type", `{"IDs":42}`},
		{"unknown field", `{"ID":["example"]}`},
		{"null request", `null`},
		{"null IDs", `{"IDs":null}`},
		{"null ID entry alongside a valid ID", `{"IDs":["__EXISTING__",null]}`},
		{"array request", `[]`},
		{"duplicate IDs field", `{"IDs":["example"],"IDs":[]}`},
		{"duplicate field with different case", `{"IDs":["example"],"ids":[]}`},
		{"multiple JSON values", `{} {"IDs":["example"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup()
			defer storage.Close()
			message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
			var selected string
			for i := range 2 {
				id, err := storage.Store(&message, nil)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					selected = id
				}
			}
			app := httptest.NewServer(apiRoutes())
			defer app.Close()
			body := strings.ReplaceAll(tc.body, "__EXISTING__", selected)
			req, err := http.NewRequest(http.MethodDelete, app.URL+"/api/v1/messages", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("invalid body returned %d, want 400", resp.StatusCode)
			}
			if got := storage.CountTotal(); got != 2 {
				t.Errorf("invalid body left %d messages, want 2", got)
			}
		})
	}
}

func TestBulkDeleteAcceptsCaseInsensitiveIDs(t *testing.T) {
	setup()
	defer storage.Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
	selected, err := storage.Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	remaining, err := storage.Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer(apiRoutes())
	defer app.Close()
	body, err := json.Marshal(map[string][]string{"ids": {selected}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodDelete, app.URL+"/api/v1/messages", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := app.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	messages, err := storage.List(0, 0, 10)
	if resp.StatusCode != http.StatusOK || err != nil || len(messages) != 1 || messages[0].ID != remaining {
		t.Fatalf("case-insensitive delete: status=%d remaining=%d error=%v", resp.StatusCode, len(messages), err)
	}
}

func TestBulkDeleteStillAcceptsDocumentedEmptyRequests(t *testing.T) {
	for _, body := range []string{"", "  ", `{}`, `{"IDs":[]}`} {
		t.Run("body="+body, func(t *testing.T) {
			setup()
			defer storage.Close()
			message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
			if _, err := storage.Store(&message, nil); err != nil {
				t.Fatal(err)
			}
			app := httptest.NewServer(apiRoutes())
			defer app.Close()
			req, err := http.NewRequest(http.MethodDelete, app.URL+"/api/v1/messages", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			resp, err := app.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || storage.CountTotal() != 0 {
				t.Fatalf("empty delete request returned %d or did not delete", resp.StatusCode)
			}
		})
	}
}
