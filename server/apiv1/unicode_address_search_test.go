package apiv1

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestScopedUnicodeAddressFilterCursorPages(t *testing.T) {
	f := newVerificationFixture(t, "messages", "unrelated")
	ctx := context.Background()
	other, err := storage.CreateProjectEnvironment(ctx, f.project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	store := func(environment, name string) string {
		t.Helper()
		message := []byte(fmt.Sprintf("From: %s <sender@example.test>\r\nTo: target@example.test\r\nSubject: Synthetic\r\n\r\nBody", mime.QEncoding.Encode("utf-8", name)))
		id, err := storage.StoreInEnvironment(ctx, environment, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ids := []string{store(f.environment, "Élodie"), store(f.environment, "Élodie"), store(f.environment, "Élodie")}
	store(f.environment, "Elodie")
	foreign := store(other.ID, "Élodie")
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE mailbox SET Created = ?`, int64(1700000000000)); err != nil {
		database.Close()
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	type page struct {
		Messages []struct{ ID string } `json:"messages"`
		Total    int                   `json:"total"`
		Next     string                `json:"next_cursor"`
	}
	request := func(environment, cursor string) *httptest.ResponseRecorder {
		t.Helper()
		values := url.Values{"query": {"from:ÉLODIE"}, "cursor": {cursor}, "limit": {"1"}}
		r := httptest.NewRequest(http.MethodGet, "/?"+values.Encode(), nil)
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "messages"})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		EnvironmentMessages(w, r)
		return w
	}
	cursor := ""
	for i, want := range ids {
		w := request(f.environment, cursor)
		var result page
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Total != len(ids) || len(result.Messages) != 1 || result.Messages[0].ID != want {
			t.Fatalf("page %d: status=%d total=%d count=%d", i, w.Code, result.Total, len(result.Messages))
		}
		if i == 0 && (result.Next == "" || request(other.ID, result.Next).Code != http.StatusBadRequest) {
			t.Fatal("cursor was absent or accepted in another environment")
		}
		if (i < len(ids)-1) != (result.Next != "") {
			t.Fatal("unexpected continuation")
		}
		cursor = result.Next
	}
	w := request(other.ID, "")
	var result page
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Total != 1 || len(result.Messages) != 1 || result.Messages[0].ID != foreign {
		t.Fatal("other environment results were incorrect")
	}
	if err := storage.RevokeProjectRole(ctx, f.project.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, ""); w.Code != http.StatusNotFound {
		t.Fatalf("revoked viewer returned %d", w.Code)
	}
}
