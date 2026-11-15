package apiv1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestWebhookSchemaAssertionRechecksRevokedAccess(t *testing.T) {
	f := newVerificationFixture(t, "sms", "synthetic")
	ctx := context.Background()
	id, err := storage.StoreWebhookInEnvironment(ctx, f.environment, "POST", "/synthetic", "", nil, []byte(`{"state":"sent"}`), "application/json", "")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := storage.IssueServiceToken(ctx, f.environment, "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: f.environment, Role: token.Role}
	request := func(requestCtx context.Context) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"schema_json":"{\"type\":\"object\"}"}`)).WithContext(requestCtx)
		return mux.SetURLVars(r, map[string]string{"env": f.environment, "kind": "webhooks", "record": id})
	}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		environmentWebhookSchemaAssertion(w, request(websession.WithServicePrincipal(ctx, service)), func(ctx context.Context, body, schema []byte) (string, error) {
			close(started)
			<-release
			return qa.CheckJSONSchema(ctx, body, schema)
		})
		done <- w.Code
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("schema check did not start")
	}
	if err := storage.RevokeServiceToken(ctx, f.environment, token.ID); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	select {
	case status := <-done:
		if status != http.StatusNotFound {
			t.Fatalf("revoked identity received %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("schema check did not finish")
	}
	w := httptest.NewRecorder()
	EnvironmentWebhookSchemaAssertion(w, request(websession.WithPrincipal(ctx, f.principal)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"matched":true`) {
		t.Fatalf("authorized retry returned %d", w.Code)
	}
}
