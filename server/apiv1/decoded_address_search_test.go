package apiv1

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestScopedDecodedAddressSearchCursor(t *testing.T) {
	f := newVerificationFixture(t, "messages", "unrelated")
	ctx := context.Background()
	other, err := storage.CreateProjectEnvironment(ctx, f.project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	store := func(environment string) string {
		t.Helper()
		message := []byte(fmt.Sprintf("From: %s <sender@example.test>\r\nTo: target@example.test\r\nSubject: Synthetic\r\n\r\nBody", mime.QEncoding.Encode("utf-8", "Élodie & Co")))
		id, err := storage.StoreInEnvironment(ctx, environment, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := store(f.environment), store(f.environment)
	foreign := store(other.ID)
	type page struct {
		Messages []struct{ ID string } `json:"messages"`
		Total    int                   `json:"total"`
		Next     string                `json:"next_cursor"`
	}
	request := func(environment, query, cursor string) *httptest.ResponseRecorder {
		t.Helper()
		values := url.Values{"query": {query}, "cursor": {cursor}, "limit": {"1"}}
		r := httptest.NewRequest(http.MethodGet, "/?"+values.Encode(), nil)
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "messages"})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		EnvironmentMessages(w, r)
		return w
	}
	query := `from:"Élodie & Co"`
	w := request(f.environment, query, "")
	var p1, p2 page
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &p1) != nil || p1.Total != 2 || len(p1.Messages) != 1 || p1.Next == "" {
		t.Fatal("first decoded-address page was incorrect")
	}
	if request(other.ID, query, p1.Next).Code != http.StatusBadRequest {
		t.Fatal("a cursor was accepted in another environment")
	}
	w = request(f.environment, query, p1.Next)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p2) != nil || p2.Total != 2 || len(p2.Messages) != 1 || p2.Next != "" || p1.Messages[0].ID == p2.Messages[0].ID {
		t.Fatal("second decoded-address page was incorrect")
	}
	seen := map[string]bool{p1.Messages[0].ID: true, p2.Messages[0].ID: true}
	if !seen[first] || !seen[second] || seen[foreign] {
		t.Fatal("decoded-address pages crossed environments")
	}
	w = request(f.environment, "-"+query, "")
	var excluded page
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &excluded) != nil || excluded.Total != 1 || len(excluded.Messages) != 1 || excluded.Messages[0].ID != f.record {
		t.Fatal("negative decoded-address filter returned the wrong record")
	}
}
