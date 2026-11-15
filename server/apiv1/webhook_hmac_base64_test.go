package apiv1

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestWebhookHMACBase64ScopeAndRecovery(t *testing.T) {
	f := newVerificationFixture(t, "sms", "synthetic")
	ctx := context.Background()
	const secret = "synthetic-base64-secret"
	body := []byte{'a', 0xff, '\n', 'b'}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	store := func(environment string, values []string) string {
		t.Helper()
		id, err := storage.StoreWebhookInEnvironment(ctx, environment, "POST", "/synthetic", "", map[string][]string{"X-Signature": values}, body, "application/octet-stream", "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := store(f.environment, []string{signature})
	ambiguous := store(f.environment, []string{signature, signature})
	malformed := store(f.environment, []string{strings.TrimSuffix(signature, "=")})
	otherProject, err := storage.CreateProject(ctx, f.project.GroupID, "Other synthetic project")
	if err != nil {
		t.Fatal(err)
	}
	other, err := storage.ListProjectEnvironments(ctx, otherProject.ID)
	if err != nil || len(other) != 1 {
		t.Fatal("other environment missing")
	}
	foreign := store(other[0].ID, []string{signature})
	request := func(environment, record, header, key, encoding string) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(map[string]string{"header": header, "secret": key, "encoding": encoding})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(payload))
		r = mux.SetURLVars(r, map[string]string{"env": environment, "kind": "webhooks", "record": record})
		r = r.WithContext(websession.WithPrincipal(r.Context(), f.principal))
		w := httptest.NewRecorder()
		EnvironmentWebhookHMACAssertion(w, r)
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), signature) {
			t.Fatal("signature check exposed private values or was cacheable")
		}
		return w
	}
	for _, tc := range []struct {
		name, environment, record, header, key, encoding, reason string
		status                                                   int
	}{
		{"match", f.environment, id, "x-signature", secret, "base64", "match", 200},
		{"wrong secret", f.environment, id, "X-Signature", "synthetic-wrong", "base64", "mismatch", 200},
		{"malformed signature", f.environment, malformed, "X-Signature", secret, "base64", "mismatch", 200},
		{"missing header", f.environment, id, "X-Missing", secret, "base64", "missing", 200},
		{"repeated signature", f.environment, ambiguous, "X-Signature", secret, "base64", "", 422},
		{"unsupported encoding", f.environment, id, "X-Signature", secret, "base64url", "", 400},
		{"restricted header", f.environment, id, "Authorization", secret, "base64", "", 400},
		{"foreign record", f.environment, foreign, "X-Signature", secret, "base64", "", 404},
		{"foreign environment", other[0].ID, foreign, "X-Signature", secret, "base64", "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(tc.environment, tc.record, tc.header, tc.key, tc.encoding)
			if w.Code != tc.status || tc.reason != "" && !strings.Contains(w.Body.String(), `"reason":"`+tc.reason+`"`) {
				t.Fatalf("got status %d, wanted %d and result %q", w.Code, tc.status, tc.reason)
			}
		})
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE webhook_requests SET BodySize = 0 WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, "X-Signature", secret, "base64"); w.Code != 422 {
		t.Fatal("corrupted capture was accepted")
	}
	if _, err := db.Exec(`UPDATE webhook_requests SET BodySize = ? WHERE ID = ?`, len(body), id); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, "X-Signature", secret, "base64"); w.Code != 200 || !strings.Contains(w.Body.String(), `"matched":true`) {
		t.Fatal("check did not recover after repair")
	}
	if err := storage.RevokeProjectRole(ctx, f.project.ID, f.principal.Issuer, f.principal.Subject); err != nil {
		t.Fatal(err)
	}
	if w := request(f.environment, id, "X-Signature", secret, "base64"); w.Code != 404 {
		t.Fatal("revoked user retained access")
	}
}
