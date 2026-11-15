package apiv1

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestWebhookHMACAssertionScopeAndRecovery(t *testing.T) {
	f := newVerificationFixture(t, "sms", "synthetic")
	ctx := context.Background()
	const secret = "synthetic-check-secret"
	body := []byte{'a', 0xff, '\n', 'b'}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	header := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	store := func(environment string, headers map[string][]string) string {
		t.Helper()
		id, err := storage.StoreWebhookInEnvironment(ctx, environment, "POST", "/synthetic", "", headers, body, "application/octet-stream", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := store(f.environment, map[string][]string{"X-Signature": {header}})
	ambiguous := store(f.environment, map[string][]string{"X-Signature": {header, "different"}})
	otherProject, err := storage.CreateProject(ctx, f.project.GroupID, "Other synthetic project")
	if err != nil {
		t.Fatal(err)
	}
	other, err := storage.ListProjectEnvironments(ctx, otherProject.ID)
	if err != nil || len(other) != 1 {
		t.Fatal("other environment missing")
	}
	foreign := store(other[0].ID, map[string][]string{"X-Signature": {header}})
	request := func(environment, record string, payload []byte) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(payload))
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "webhooks", "record": record})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		EnvironmentWebhookHMACAssertion(w, r)
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), header) {
			t.Fatal("signature check exposed private values or was cacheable")
		}
		return w
	}
	payload := func(name, key, prefix string) []byte {
		data, _ := json.Marshal(map[string]string{"header": name, "secret": key, "prefix": prefix})
		return data
	}
	for _, tc := range []struct {
		name, environment, record, header, key, prefix, reason string
		status                                                 int
	}{
		{"match", f.environment, id, "x-signature", secret, "sha256=", "match", 200},
		{"wrong key", f.environment, id, "X-Signature", "synthetic-wrong", "sha256=", "mismatch", 200},
		{"missing", f.environment, id, "X-Missing", secret, "sha256=", "missing", 200},
		{"wrong prefix", f.environment, id, "X-Signature", secret, "other=", "mismatch", 200},
		{"ambiguous", f.environment, ambiguous, "X-Signature", secret, "sha256=", "", 422},
		{"credential header", f.environment, id, "Authorization", secret, "", "", 400},
		{"cookie header", f.environment, id, "cOoKiE", secret, "", "", 400},
		{"proxy credential header", f.environment, id, "Proxy-Authorization", secret, "", "", 400},
		{"foreign record", f.environment, foreign, "X-Signature", secret, "sha256=", "", 404},
		{"foreign environment", other[0].ID, foreign, "X-Signature", secret, "sha256=", "", 404},
		{"latest", f.environment, "latest", "X-Signature", secret, "sha256=", "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(tc.environment, tc.record, payload(tc.header, tc.key, tc.prefix))
			if w.Code != tc.status {
				t.Fatalf("got %d, want %d", w.Code, tc.status)
			}
			if tc.reason != "" && !strings.Contains(w.Body.String(), `"reason":"`+tc.reason+`"`) {
				t.Fatal("incorrect assertion result")
			}
		})
	}
	if w := request(f.environment, id, []byte(`{"header":"X-Signature","secret":"a","secret":"b"}`)); w.Code != 400 {
		t.Fatal("ambiguous JSON request was accepted")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE webhook_requests SET BodySize = 0 WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, payload("X-Signature", secret, "sha256=")); w.Code != 422 {
		t.Fatal("corrupted body length was accepted")
	}
	if _, err := db.Exec(`UPDATE webhook_requests SET BodySize = ? WHERE ID = ?`, len(body), id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, strings.Repeat(" ", storage.MaxWebhookReplayHeaderBytes+1), id); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, payload("X-Signature", secret, "sha256=")); w.Code != 422 {
		t.Fatal("oversized captured headers were accepted")
	}
	encoded, err := json.Marshal(map[string][]string{"X-Signature": {header}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE webhook_requests SET Headers = ? WHERE ID = ?`, string(encoded), id); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, payload("X-Signature", secret, "sha256=")); w.Code != 200 || !strings.Contains(w.Body.String(), `"matched":true`) {
		t.Fatal("check did not recover after repair")
	}
	var persisted bool
	if err := db.QueryRow(`SELECT instr(CAST(Body AS TEXT), ?) > 0 OR instr(Headers, ?) > 0 FROM webhook_requests WHERE ID = ?`, secret, secret, id).Scan(&persisted); err != nil || persisted {
		t.Fatal("signature-check secret was stored in the capture")
	}
	if err := storage.RevokeProjectRole(ctx, f.project.ID, f.principal.Issuer, f.principal.Subject); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, payload("X-Signature", secret, "sha256=")); w.Code != 404 {
		t.Fatal("revoked user retained access")
	}
}

func TestWebhookHMACAssertionRechecksRevokedService(t *testing.T) {
	f := newVerificationFixture(t, "sms", "synthetic")
	ctx := context.Background()
	id, err := storage.StoreWebhookInEnvironment(ctx, f.environment, "POST", "/synthetic", "", map[string][]string{"X-Signature": {"00"}}, []byte("body"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := storage.IssueServiceToken(ctx, f.environment, "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.ServicePrincipal{ID: token.ID, EnvironmentID: f.environment, Role: token.Role}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"header":"X-Signature","secret":"synthetic","encoding":"base64"}`))
	r = mux.SetURLVars(r, map[string]string{"env": f.environment, "kind": "webhooks", "record": id})
	r = r.WithContext(websession.WithServicePrincipal(r.Context(), service))
	started, release, result := make(chan struct{}), make(chan struct{}), make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		environmentWebhookHMACAssertion(w, r, func(ctx context.Context, body, headers []byte, check qa.WebhookHMACAssertion) (string, error) {
			close(started)
			<-release
			return qa.CheckWebhookHMAC(ctx, body, headers, check)
		})
		result <- w.Code
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("check did not start")
	}
	if err := storage.RevokeServiceToken(ctx, f.environment, token.ID); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	select {
	case got := <-result:
		if got != 404 {
			t.Fatalf("revoked service received %d", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("check did not finish")
	}
}
