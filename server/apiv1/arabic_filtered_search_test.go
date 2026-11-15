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

func TestScopedArabicTextWithEmailFiltersAcrossCursorPages(t *testing.T) {
	f := newVerificationFixture(t, "messages", "unrelated")
	ctx := context.Background()
	other, err := storage.CreateProjectEnvironment(ctx, f.project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	store := func(environment, sender, recipient, body string) string {
		t.Helper()
		message := []byte(fmt.Sprintf("From: %s <sender@example.test>\r\nTo: %s\r\nSubject: Synthetic\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", mime.QEncoding.Encode("utf-8", sender), recipient, body))
		id, err := storage.StoreInEnvironment(ctx, environment, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ids := []string{
		store(f.environment, "Élodie", "allowed@example.test", "رسالة عربي رقم واحد"),
		store(f.environment, "Élodie", "allowed@example.test", "رسالة عربي رقم اثنين"),
		store(f.environment, "Élodie", "allowed@example.test", "رسالة عربي رقم ثلاثة"),
		store(f.environment, "Élodie", "allowed@example.test", "رسالة عربي رقم أربعة"),
	}
	store(f.environment, "Élodie", "blocked@example.test", "رسالة عربي")
	store(f.environment, "Other", "allowed@example.test", "رسالة عربي")
	store(f.environment, "Élodie", "allowed@example.test", "English only")
	foreign := store(other.ID, "Élodie", "allowed@example.test", "رسالة عربي")

	// Exercise descending capture time and the ID tiebreaker across the pages.
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	for i, created := range []int64{1700000000002, 1700000000001, 1700000000001, 1700000000000} {
		if _, err := database.Exec(`UPDATE mailbox SET Created = ? WHERE ID = ?`, created, ids[i]); err != nil {
			database.Close()
			t.Fatal(err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	middle := []string{ids[1], ids[2]}
	slices.Sort(middle)
	slices.Reverse(middle)
	want := []string{ids[0], middle[0], middle[1], ids[3]}

	const query = "عربي from:ÉLODIE -to:blocked@example.test"
	type page struct {
		Messages []struct{ ID string } `json:"messages"`
		Total    int                   `json:"total"`
		Next     string                `json:"next_cursor"`
	}
	request := func(environment, term, cursor string) *httptest.ResponseRecorder {
		t.Helper()
		values := url.Values{"query": {term}, "cursor": {cursor}, "limit": {"2"}}
		r := httptest.NewRequest(http.MethodGet, "/?"+values.Encode(), nil)
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "messages"})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		EnvironmentMessages(w, r)
		return w
	}
	read := func(environment, cursor string, total int, expected []string) page {
		t.Helper()
		w := request(environment, query, cursor)
		var result page
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Total != total || len(result.Messages) != len(expected) {
			t.Fatalf("search status=%d total=%d count=%d", w.Code, result.Total, len(result.Messages))
		}
		for i, id := range expected {
			if result.Messages[i].ID != id {
				t.Fatalf("result %d was out of order or crossed environments", i)
			}
		}
		return result
	}
	first := read(f.environment, "", 4, want[:2])
	if first.Next == "" {
		t.Fatal("first page did not provide a cursor")
	}
	if w := request(other.ID, query, first.Next); w.Code != http.StatusBadRequest {
		t.Fatalf("cross-environment cursor returned %d", w.Code)
	}
	if w := request(f.environment, "عربي from:ÉLODIE", first.Next); w.Code != http.StatusBadRequest {
		t.Fatalf("cursor with changed filters returned %d", w.Code)
	}
	if second := read(f.environment, first.Next, 4, want[2:]); second.Next != "" {
		t.Fatal("last page unexpectedly provided a cursor")
	}
	if otherPage := read(other.ID, "", 1, []string{foreign}); otherPage.Next != "" {
		t.Fatal("other environment unexpectedly had another page")
	}
	if err := storage.RevokeProjectRole(ctx, f.project.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, query, first.Next); w.Code != http.StatusNotFound {
		t.Fatalf("revoked viewer returned %d", w.Code)
	}
}
