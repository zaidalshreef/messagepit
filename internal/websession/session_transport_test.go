package websession

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLocalSessionRequiresSecureTransport(t *testing.T) {
	manager, err := NewLocal("https://devlab.example", "/", func(context.Context, string, string) (Principal, error) {
		return Principal{Issuer: LocalIssuer, Subject: "alice", Admin: true}, nil
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := CurrentPrincipal(r.Context()); !ok {
			t.Error("protected handler received no principal")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	form := url.Values{"username": {"alice"}, "password": {"synthetic-password"}}
	login := httptest.NewRequest(http.MethodPost, "https://devlab.example/auth/login", strings.NewReader(form.Encode()))
	login.RemoteAddr = "203.0.113.10:1234"
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	login.Header.Set("Origin", "https://devlab.example")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, login)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 || !w.Result().Cookies()[0].Secure {
		t.Fatalf("secure login failed: %d", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	request := func(method, target, remote string, tls, websocket bool) int {
		t.Helper()
		scheme := "http"
		if tls {
			scheme = "https"
		}
		r := httptest.NewRequest(method, scheme+"://devlab.example"+target, nil)
		r.RemoteAddr = remote
		r.AddCookie(cookie)
		r.Header.Set("Origin", "https://devlab.example")
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		if websocket {
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	for _, tc := range []struct {
		method, target string
		websocket      bool
	}{
		{http.MethodGet, "/api/v1/me", false},
		{http.MethodGet, "/api/events", true},
		{http.MethodPost, "/auth/logout", false},
	} {
		if got := request(tc.method, tc.target, "203.0.113.10:1234", false, tc.websocket); got != http.StatusForbidden {
			t.Errorf("remote plaintext %s %s returned %d, want 403", tc.method, tc.target, got)
		}
	}
	if got := request(http.MethodGet, "/api/v1/me", "203.0.113.10:1234", true, false); got != http.StatusNoContent {
		t.Errorf("direct TLS session returned %d", got)
	}
	if got := request(http.MethodGet, "/api/v1/me", "127.0.0.1:1234", false, false); got != http.StatusNoContent {
		t.Errorf("loopback proxy session returned %d", got)
	}
}
