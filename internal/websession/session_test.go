package websession

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
)

func localTestManager(t *testing.T, admin bool) *Manager {
	t.Helper()
	m, err := NewLocal("http://127.0.0.1:8025", "/", func(_ context.Context, username, password string) (Principal, error) {
		if username != "alice" || password != "test-password" {
			return Principal{}, errors.New("invalid credentials")
		}
		return Principal{Issuer: LocalIssuer, Subject: username, Admin: admin, LocalVersion: 1}, nil
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func signInForTest(t *testing.T, handler http.Handler, returnTo string) *http.Cookie {
	t.Helper()
	form := url.Values{"username": {"alice"}, "password": {"test-password"}, "return_to": {returnTo}}
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8025/auth/login", strings.NewReader(form.Encode()))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://127.0.0.1:8025")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != returnTo {
		t.Fatalf("sign-in returned %d, location %q", w.Code, w.Header().Get("Location"))
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == sessionCookie {
			return cookie
		}
	}
	t.Fatal("session cookie missing")
	return nil
}

func TestServiceTokenIsRestrictedToEnvironmentAPI(t *testing.T) {
	m := localTestManager(t, false)
	m.SetTokenValidator(func(_ context.Context, token string) (ServicePrincipal, error) {
		if token != "valid" {
			return ServicePrincipal{}, errors.New("invalid")
		}
		return ServicePrincipal{EnvironmentID: "env-a", Role: access.Viewer}, nil
	})
	handler := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := CurrentServicePrincipal(r.Context())
		if !ok || principal.EnvironmentID != "env-a" || principal.Role != access.Viewer {
			t.Errorf("invalid service principal: %+v", principal)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{"/api/v1/environments/env-a/messages", "valid", http.StatusNoContent},
		{"/api/v1/environments/env-a/messages", "invalid", http.StatusUnauthorized},
		{"/api/v1/messages", "valid", http.StatusUnauthorized},
		{"/api/v1/groups", "valid", http.StatusUnauthorized},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s returned %d, want %d", tc.path, w.Code, tc.want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/env-a/messages", nil)
	r.Header.Set("Authorization", "Bearer valid")
	r.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("insecure remote request with forged forwarded headers returned %d", w.Code)
	}
}

func TestLocalSessionProtectsRequestsAndLogoutRevokesIt(t *testing.T) {
	m := localTestManager(t, true)
	var auditEvents []string
	m.SetAuditHook(func(principal Principal, action string) {
		if principal.Subject != "alice" {
			t.Errorf("wrong session audit principal: %+v", principal)
		}
		auditEvents = append(auditEvents, action)
	})
	var lifetime context.Context
	var principal Principal
	handler := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lifetime = Lifetime(r.Context())
		principal, _ = CurrentPrincipal(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8025/api/v1/messages", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous API request returned %d", w.Code)
	}
	cookie := signInForTest(t, handler, "/sms?query=test")
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge <= 0 || cookie.MaxAge > int(sessionLife.Seconds()) {
		t.Fatal("session cookie is missing required protections")
	}
	request := func(method, target, origin string, websocket bool) int {
		r := httptest.NewRequest(method, "http://127.0.0.1:8025"+target, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.AddCookie(cookie)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if websocket {
			r.Header.Set("Upgrade", "websocket")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if got := request(http.MethodGet, "/api/v1/messages", "", false); got != http.StatusNoContent || lifetime == nil {
		t.Fatalf("authorized request returned %d", got)
	}
	if principal.Issuer != LocalIssuer || principal.Subject != "alice" || !principal.Admin {
		t.Fatalf("incorrect authenticated principal: %+v", principal)
	}
	if got := request(http.MethodDelete, "/api/v1/messages", "http://attacker.example", false); got != http.StatusForbidden {
		t.Fatalf("cross-origin modification returned %d", got)
	}
	if got := request(http.MethodGet, "/api/events", "http://attacker.example", true); got != http.StatusForbidden {
		t.Fatalf("cross-origin WebSocket returned %d", got)
	}
	if got := request(http.MethodDelete, "/api/v1/messages", "http://127.0.0.1:8025", false); got != http.StatusNoContent {
		t.Fatalf("same-origin modification returned %d", got)
	}
	if got := request(http.MethodPost, "/auth/logout", "http://127.0.0.1:8025", false); got != http.StatusNoContent {
		t.Fatalf("logout returned %d", got)
	}
	select {
	case <-lifetime.Done():
	case <-time.After(time.Second):
		t.Fatal("logout did not revoke the session lifetime")
	}
	if got := request(http.MethodGet, "/api/v1/messages", "", false); got != http.StatusUnauthorized {
		t.Fatalf("revoked session returned %d", got)
	}
	if len(auditEvents) != 2 || auditEvents[0] != "session.login" || auditEvents[1] != "session.logout" {
		t.Fatalf("session audit events: %v", auditEvents)
	}
}

func TestNonAdministratorCannotAccessLegacyMailbox(t *testing.T) {
	m := localTestManager(t, false)
	handler := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	cookie := signInForTest(t, handler, "/groups")
	for _, path := range []string{"/mailbox", "/api/v1/messages", "/api/v1/sms/messages", "/api/v1/webhooks", "/api/events", "/proxy"} {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8025"+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("non-administrator accessed %s: %d", path, w.Code)
		}
	}
	for _, path := range []string{"/groups", "/projects", "/workspace", "/settings", "/settings/projects", "/settings/accounts", "/api/v1/me", "/api/v1/groups", "/api/v1/projects/p1", "/dist/app.js"} {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8025"+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusNoContent {
			t.Errorf("non-administrator could not reach %s: %d", path, w.Code)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8025/", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Accept", "text/html")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/workspace" {
		t.Fatalf("non-administrator landing page: %d %q", w.Code, w.Header().Get("Location"))
	}
	for _, path := range []string{"/workspace", "/settings", "/settings/projects", "/settings/accounts"} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8025"+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://127.0.0.1:8025")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("non-administrator could write to %s: %d", path, w.Code)
		}
	}
}

func TestLocalConfigAndRedirectValidation(t *testing.T) {
	for _, tc := range []struct{ origin, webroot string }{
		{"http://app.example", "/"},
		{"https://user:password@app.example", "/"},
		{"https://app.example/path", "/"},
		{"https://app.example?secret=value", "/"},
		{"https://app.example", "/team"},
		{"https://app.example", "//team/"},
	} {
		if err := ValidateLocalConfig(tc.origin, tc.webroot); err == nil {
			t.Errorf("unsafe local configuration accepted: %q %q", tc.origin, tc.webroot)
		}
	}
	m, err := NewLocal("https://app.example", "/team/", func(context.Context, string, string) (Principal, error) {
		return Principal{}, nil
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"//attacker.example", "https://attacker.example", "/other", "/team/\\evil", "/team/%5cevil", "/team/../other", "/team/%2e%2e/other", "/team/x/../auth/logout", "/team//groups", "/team/auth/logout"} {
		if got := m.safeReturnTo(target); got != "/team/" {
			t.Errorf("unsafe return target %q became %q", target, got)
		}
	}
	for _, target := range []string{"/team/", "/team/sms?q=test", "/team/nested/?q=test"} {
		if got := m.safeReturnTo(target); got != target {
			t.Errorf("valid return target %q became %q", target, got)
		}
	}
}

func TestExpiredLocalSessionIsRejected(t *testing.T) {
	m := localTestManager(t, true)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8025/auth/login", nil)
	m.startSession(w, r, Principal{Issuer: LocalIssuer, Subject: "alice", Admin: true}, time.Now().Add(-time.Second), "/")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("session cookie missing")
	}
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8025/api/v1/me", nil)
	request.RemoteAddr = "127.0.0.1:1234"
	request.AddCookie(cookies[0])
	response := httptest.NewRecorder()
	m.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("expired session reached the application")
	})).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expired session returned %d", response.Code)
	}
}
