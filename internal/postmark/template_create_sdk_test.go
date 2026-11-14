package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// The opt-in client runs in a shared isolated network namespace with this server.
func TestClientTemplateCreateSDKFixture(t *testing.T) {
	if os.Getenv("MIM_POSTMARK_CREATE_SDK") != "1" {
		t.Skip("requires an isolated official SDK fixture")
	}
	mode := os.Getenv("MIM_POSTMARK_CREATE_MODE")
	if mode != "open" && mode != "local" {
		t.Fatal("fixture mode must be open or local")
	}
	f := newValidationFixture(t, mode)
	otherSecret := ""
	if mode == "local" {
		_, secret, err := storage.IssueServiceToken(context.Background(), f.other, "other", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		otherSecret = secret
	}
	router := mux.NewRouter()
	var creates, details, sends, validations atomic.Int64
	router.HandleFunc("/templates", func(w http.ResponseWriter, r *http.Request) { creates.Add(1); CreateClientTemplate(w, r) }).Methods("POST")
	router.HandleFunc("/templates/", func(w http.ResponseWriter, r *http.Request) { creates.Add(1); CreateClientTemplate(w, r) }).Methods("POST")
	router.HandleFunc("/templates/validate", func(w http.ResponseWriter, r *http.Request) { validations.Add(1); ValidateClientTemplate(w, r) }).Methods("POST")
	router.HandleFunc("/templates/{template}", func(w http.ResponseWriter, r *http.Request) { details.Add(1); GetClientTemplate(w, r) }).Methods("GET")
	router.HandleFunc("/email/withTemplate", func(w http.ResponseWriter, r *http.Request) { sends.Add(1); CreateTemplateMessage(w, r) }).Methods("POST")
	server := httptest.NewServer(router)
	defer server.Close()
	fixture, err := json.Marshal(map[string]any{"endpoint": server.URL, "mode": mode, "environment": f.env, "other": f.other, "writer": f.writer, "viewer": f.viewer, "otherWriter": otherSecret})
	if err != nil || os.WriteFile("/exchange/fixture.json", fixture, 0600) != nil {
		t.Fatal("could not publish isolated fixture")
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err := os.Stat("/exchange/done"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("SDK client did not complete")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if creates.Load() < 6 || details.Load() < 3 || sends.Load() < 2 || validations.Load() < 2 {
		t.Fatal("SDK fixture did not exercise required requests")
	}
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_templates`).Scan(&count); err != nil || count != 4 {
		t.Fatal("unexpected template count")
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatal("SDK message not captured in authorized environment")
	}
	found := map[string]bool{}
	for _, item := range items {
		found[item.Subject] = true
	}
	if !found["Hello SDK"] || !found["Layout SDK"] {
		t.Fatal("SDK template subjects missing")
	}
	other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
	if err != nil || len(other) != 0 {
		t.Fatal("SDK capture crossed environment")
	}
}
