package postmark

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

// Opt-in fixture for the official .NET client in testdata/dotnet-client.
// The client and this test must share a network namespace and /exchange.
func TestDotnetTemplateClientFixture(t *testing.T) {
	if os.Getenv("MIM_POSTMARK_DOTNET_FIXTURE") != "1" {
		t.Skip("requires isolated official .NET client fixture")
	}
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	template, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Synthetic {{name}}"})
	if err != nil {
		t.Fatal(err)
	}
	var clientID int64
	if err := f.db.QueryRow(`SELECT ClientID FROM template_client_identities WHERE EnvironmentID = ? AND TemplateID = ?`, f.env, template.ID).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	var nullIDRequests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "fixture read error", http.StatusBadRequest)
			return
		}
		var message map[string]json.RawMessage
		if r.URL.Path == "/email/batchWithTemplates" {
			var batch struct{ Messages []json.RawMessage }
			if json.Unmarshal(body, &batch) == nil && len(batch.Messages) > 0 {
				_ = json.Unmarshal(batch.Messages[0], &message)
			}
		} else {
			_ = json.Unmarshal(body, &message)
		}
		if id, ok := message["TemplateId"]; ok && bytes.Equal(bytes.TrimSpace(id), []byte("null")) {
			nullIDRequests.Add(1)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		switch r.URL.Path {
		case "/email/withTemplate":
			CreateTemplateMessage(w, r)
		case "/email/batchWithTemplates":
			CreateTemplateBatch(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	fixture, err := json.Marshal(map[string]any{"endpoint": server.URL + "/", "token": f.writer, "viewer": f.viewer, "clientId": clientID})
	if err != nil || os.WriteFile("/exchange/fixture.json", fixture, 0600) != nil {
		t.Fatal("could not publish isolated fixture")
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join("/exchange", "done")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(".NET client did not complete")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if nullIDRequests.Load() < 2 {
		t.Fatal("client did not serialize nullable template IDs")
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 3 {
		t.Fatalf("client captured %d messages: %v", len(items), err)
	}
	for _, item := range items {
		if item.Subject != "Hello synthetic" {
			t.Fatal("client selected the wrong template")
		}
	}
	other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
	if err != nil || len(other) != 0 {
		t.Fatal("client capture crossed environments")
	}
}
