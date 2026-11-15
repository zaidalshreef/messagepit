package apiv1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestEnvironmentTokensAcceptOneYearLifetime(t *testing.T) {
	f := newVerificationFixture(t, "messages", "synthetic")
	if err := storage.GrantProjectRole(context.Background(), f.project.ID, websession.LocalIssuer, "alice", access.Admin); err != nil {
		t.Fatal(err)
	}

	request := func(ttlSeconds int64) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"name":"QA integration","role":"developer","ttl_seconds":%d}`, ttlSeconds)
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		r = mux.SetURLVars(r, map[string]string{"env": f.environment})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		EnvironmentTokens(w, r)
		return w
	}

	maxSeconds := int64((365 * 24 * time.Hour) / time.Second)
	w := request(maxSeconds)
	var response struct {
		Token  storage.ServiceToken `json:"token"`
		Secret string               `json:"secret"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Secret == "" {
		t.Fatalf("one-year credential returned %d: %s", w.Code, w.Body.String())
	}
	if response.Token.Expires.Sub(response.Token.Created) != 365*24*time.Hour {
		t.Fatalf("one-year credential expiry is %s", response.Token.Expires.Sub(response.Token.Created))
	}
	if w := request(maxSeconds + 1); w.Code != http.StatusBadRequest {
		t.Fatalf("credential beyond one year returned %d: %s", w.Code, w.Body.String())
	}
}
