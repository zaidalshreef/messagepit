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
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

// The opt-in SDK client shares an isolated network namespace and /exchange.
func TestClientTemplateValidationSDKFixture(t *testing.T) {
	if os.Getenv("MIM_POSTMARK_VALIDATE_SDK") != "1" {
		t.Skip("requires an isolated official SDK fixture")
	}
	mode := os.Getenv("MIM_POSTMARK_VALIDATE_MODE")
	if mode != "open" && mode != "local" {
		t.Fatal("fixture mode must be open or local")
	}
	f := newValidationFixture(t, mode)
	ctx := context.Background()
	actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	otherSecret := ""
	if mode == "local" {
		actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
		_, secret, err := storage.IssueServiceToken(ctx, f.other, "other viewer", access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		otherSecret = secret
	}
	if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Team {{team.name}}", HTML: "<p>{{name}}</p>"}); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	var validations, details atomic.Int64
	router.HandleFunc("/templates/validate", func(w http.ResponseWriter, r *http.Request) {
		validations.Add(1)
		ValidateClientTemplate(w, r)
	}).Methods("POST")
	router.HandleFunc("/templates/{template}", func(w http.ResponseWriter, r *http.Request) {
		details.Add(1)
		GetClientTemplate(w, r)
	}).Methods("GET")
	server := httptest.NewServer(router)
	defer server.Close()
	fixture, err := json.Marshal(map[string]any{"endpoint": server.URL, "mode": mode, "environment": f.env, "other": f.other, "viewer": f.viewer, "otherViewer": otherSecret})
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
	if validations.Load() < 5 || details.Load() < 2 {
		t.Fatal("SDK fixture did not exercise its required requests")
	}
	f.assertEmpty(t)
	var templates int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_templates`).Scan(&templates); err != nil || templates != 1 {
		t.Fatal("preview changed the saved template")
	}
}
