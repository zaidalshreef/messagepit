package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestBulkDeleteAPIKeepsUnselectedMessages(t *testing.T) {
	setup()
	defer storage.Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
	var ids []string
	for range 3 {
		id, err := storage.Store(&message, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	app := httptest.NewServer(apiRoutes())
	defer app.Close()
	body, err := json.Marshal(map[string]any{"IDs": []string{ids[0], "missing-id", ids[0], ids[1]}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodDelete, app.URL+"/api/v1/messages", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bulk deletion returned %d", resp.StatusCode)
	}
	remaining, err := storage.List(0, 0, 10)
	if err != nil || len(remaining) != 1 || remaining[0].ID != ids[2] {
		t.Fatalf("unselected message was not preserved: count=%d error=%v", len(remaining), err)
	}
}
