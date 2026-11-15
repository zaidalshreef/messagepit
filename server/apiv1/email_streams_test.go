package apiv1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestEnvironmentEmailStreamsAndRecipients(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	config.LocalAuth, config.OpenWorkspace = true, false
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	f := newVerificationFixture(t, "messages", "synthetic")
	request := func(method, query, body string, handler http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/?"+query, strings.NewReader(body))
		r = mux.SetURLVars(r, map[string]string{"env": f.environment, "stream": "alerts"})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	create := `{"id":"alerts","name":"Alerts","description":"Synthetic"}`
	if w := request(http.MethodPost, "", create, EnvironmentEmailStreams); w.Code != http.StatusNotFound {
		t.Fatalf("viewer created stream: %d", w.Code)
	}
	if err := storage.GrantProjectRole(context.Background(), f.project.ID, websession.LocalIssuer, "alice", access.Developer); err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodPost, "", create, EnvironmentEmailStreams); w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "", create, EnvironmentEmailStreams); w.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d", w.Code)
	}
	if w := request(http.MethodGet, "", "", EnvironmentEmailStreams); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"alerts"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPost, "stream=alerts", `{"email":"blocked@example.test"}`, EnvironmentEmailSuppressions); w.Code != http.StatusNoContent {
		t.Fatalf("add recipient: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "", "", EnvironmentEmailSuppressions); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "blocked@example.test") {
		t.Fatalf("default list leaked: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "stream=alerts", "", EnvironmentEmailSuppressions); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "blocked@example.test") {
		t.Fatalf("named list: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, "stream=alerts&stream=outbound", "", EnvironmentEmailSuppressions); w.Code != http.StatusBadRequest {
		t.Fatalf("ambiguous stream: %d", w.Code)
	}
	update := `{"name":"Alerts","description":"Synthetic","revision":1,"archived":true}`
	w := request(http.MethodPut, "", update, UpdateEnvironmentEmailStream)
	var stream storage.EmailStream
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &stream) != nil || !stream.Archived || stream.Revision != 2 {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPut, "", update, UpdateEnvironmentEmailStream); w.Code != http.StatusConflict {
		t.Fatalf("stale edit: %d", w.Code)
	}
	if w := request(http.MethodGet, "stream=alerts", "", EnvironmentEmailSuppressions); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "blocked@example.test") {
		t.Fatalf("archived list lost: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodPut, "", `{"name":"Alerts","revision":null,"archived":false,"description":""}`, UpdateEnvironmentEmailStream); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid revision: %d", w.Code)
	}
}
