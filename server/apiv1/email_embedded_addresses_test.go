package apiv1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/internal/linkcheck"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestScopedEmbeddedEmailAddressesAndAuthorization(t *testing.T) {
	f := newVerificationFixture(t, "messages", "unrelated")
	ctx := context.Background()
	otherProject, err := storage.CreateProject(ctx, f.project.GroupID, "Other project")
	if err != nil {
		t.Fatal(err)
	}
	other, err := storage.ListProjectEnvironments(ctx, otherProject.ID)
	if err != nil || len(other) != 1 {
		t.Fatalf("other environment: %v", err)
	}
	var requests atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	raw := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Images\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<img srcset=\"%s/responsive 2x\"><style>.hero{background:url('%s/background')}</style>", receiver.URL, receiver.URL))
	id, err := storage.StoreInEnvironment(ctx, f.environment, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := storage.StoreInEnvironment(ctx, other[0].ID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(environment, record string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "messages", "record": record})
		return r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
	}
	response := httptest.NewRecorder()
	EnvironmentEmailLinks(response, request(f.environment, id))
	var addresses linkcheck.WebAddresses
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &addresses) != nil || addresses.Truncated || !slices.Contains(addresses.Links, receiver.URL+"/responsive") || !slices.Contains(addresses.Links, receiver.URL+"/background") {
		t.Fatalf("scoped inspection returned %d, incomplete=%t", response.Code, addresses.Truncated)
	}
	for _, target := range []struct{ environment, record string }{{other[0].ID, foreign}, {f.environment, foreign}} {
		response = httptest.NewRecorder()
		EnvironmentEmailLinks(response, request(target.environment, target.record))
		if response.Code != http.StatusNotFound {
			t.Fatalf("cross-project inspection returned %d", response.Code)
		}
	}
	if err := storage.RevokeProjectRole(ctx, f.project.ID, f.principal.Issuer, f.principal.Subject); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	EnvironmentEmailLinks(response, request(f.environment, id))
	if response.Code != http.StatusNotFound || requests.Load() != 0 {
		t.Fatal("revoked access was allowed or a destination was contacted")
	}
}
