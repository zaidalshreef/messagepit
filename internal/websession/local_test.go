package websession

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLocalSignInUsesProtectedSessions(t *testing.T) {
	var active atomic.Bool
	active.Store(true)
	manager, err := NewLocal("http://127.0.0.1:8025", "/", func(_ context.Context, user, password string) (Principal, error) {
		if user != "alice" || password != "valid-password" {
			return Principal{}, errors.New("invalid credentials")
		}
		return Principal{Issuer: LocalIssuer, Subject: user, LocalVersion: 1}, nil
	}, func(context.Context, Principal) bool { return active.Load() })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := CurrentPrincipal(r.Context()); !ok {
			t.Error("authenticated request has no principal")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	request := func(method, path string, form url.Values, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:8025"+path, strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	page := request(http.MethodGet, "/auth/login", nil, "", nil)
	if page.Code != http.StatusOK || page.Header().Get("Referrer-Policy") != "same-origin" || !strings.Contains(page.Body.String(), `name="username"`) || !strings.Contains(page.Body.String(), "MIM DevLab") || !strings.Contains(page.Body.String(), `src="/favicon.svg?dev"`) || !strings.Contains(page.Body.String(), `href="/favicon.ico?dev"`) || strings.Contains(page.Body.String(), "SSO") {
		t.Fatal("local sign-in page was not displayed")
	}
	checkAppearanceCSP := func(page *httptest.ResponseRecorder) string {
		t.Helper()
		policy := page.Header().Get("Content-Security-Policy")
		match := regexp.MustCompile(`script-src 'nonce-([A-Za-z0-9_-]+)'`).FindStringSubmatch(policy)
		if len(match) != 2 || strings.Contains(policy, "script-src 'self'") || !strings.Contains(page.Body.String(), `src="/theme.js?dev" nonce="`+match[1]+`"`) || !strings.Contains(page.Body.String(), `data-devlab-theme-select`) || !strings.Contains(page.Body.String(), `src="/auth-language.js?dev" nonce="`+match[1]+`"`) || !strings.Contains(page.Body.String(), `data-auth-language`) {
			t.Fatal("appearance and language controls must use the matching CSP nonce")
		}
		return match[1]
	}
	firstNonce := checkAppearanceCSP(page)
	signedOut := request(http.MethodGet, "/auth/signed-out", nil, "", nil)
	if signedOut.Code != http.StatusOK || !strings.Contains(signedOut.Body.String(), "MIM DevLab") || !strings.Contains(signedOut.Body.String(), `href="/auth/login"`) || !strings.Contains(signedOut.Body.String(), `href="/favicon.ico?dev"`) {
		t.Fatal("branded signed-out page was not displayed")
	}
	if checkAppearanceCSP(signedOut) == firstNonce {
		t.Fatal("authentication pages reused a CSP nonce")
	}
	defaultForm := url.Values{"username": {"alice"}, "password": {"valid-password"}, "return_to": {"/"}}
	defaultLogin := request(http.MethodPost, "/auth/login", defaultForm, "http://127.0.0.1:8025", nil)
	if defaultLogin.Code != http.StatusSeeOther || defaultLogin.Header().Get("Location") != "/workspace" {
		t.Fatalf("default local sign-in returned %d to %q", defaultLogin.Code, defaultLogin.Header().Get("Location"))
	}
	form := url.Values{"username": {"alice"}, "password": {"valid-password"}, "return_to": {"/projects"}}
	if w := request(http.MethodPost, "/auth/login", form, "https://attacker.example", nil); w.Code != http.StatusForbidden {
		t.Fatal("cross-origin sign-in was accepted")
	}
	bad := url.Values{"username": {"alice"}, "password": {"private-wrong-password"}}
	if w := request(http.MethodPost, "/auth/login", bad, "http://127.0.0.1:8025", nil); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "private-wrong-password") {
		t.Fatal("invalid local credentials were not safely rejected")
	}
	login := request(http.MethodPost, "/auth/login", form, "http://127.0.0.1:8025", nil)
	if login.Code != http.StatusSeeOther || login.Header().Get("Location") != "/projects" {
		t.Fatalf("local sign-in returned %d", login.Code)
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("local sign-in did not issue a protected session cookie")
	}
	if w := request(http.MethodGet, "/api/v1/me", nil, "", cookies[0]); w.Code != http.StatusNoContent {
		t.Fatal("local session was not accepted")
	}
	active.Store(false)
	if w := request(http.MethodGet, "/api/v1/me", nil, "", cookies[0]); w.Code != http.StatusUnauthorized {
		t.Fatal("disabled account retained a session")
	}
}

func TestPublicBrandAssetDoesNotExposeOtherPaths(t *testing.T) {
	manager, err := NewLocal("http://127.0.0.1:8025", "/sandbox/", func(context.Context, string, string) (Principal, error) {
		return Principal{}, errors.New("invalid")
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sandbox/mim-logo.png" && r.URL.Path != "/sandbox/favicon.svg" && r.URL.Path != "/sandbox/favicon.ico" && r.URL.Path != "/sandbox/devlab-font-regular.woff2" && r.URL.Path != "/sandbox/devlab-font-semibold.woff2" && r.URL.Path != "/sandbox/devlab-arabic-regular.woff2" && r.URL.Path != "/sandbox/devlab-arabic-semibold.woff2" && r.URL.Path != "/sandbox/auth-language.js" {
			t.Errorf("unexpected public path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/sandbox/mim-logo.png", http.StatusNoContent},
		{http.MethodHead, "/sandbox/mim-logo.png", http.StatusNoContent},
		{http.MethodGet, "/sandbox/favicon.svg", http.StatusNoContent},
		{http.MethodGet, "/sandbox/favicon.ico", http.StatusNoContent},
		{http.MethodHead, "/sandbox/favicon.ico", http.StatusNoContent},
		{http.MethodGet, "/sandbox/devlab-font-regular.woff2", http.StatusNoContent},
		{http.MethodHead, "/sandbox/devlab-font-semibold.woff2", http.StatusNoContent},
		{http.MethodGet, "/sandbox/devlab-arabic-regular.woff2", http.StatusNoContent},
		{http.MethodHead, "/sandbox/devlab-arabic-semibold.woff2", http.StatusNoContent},
		{http.MethodGet, "/sandbox/auth-language.js", http.StatusNoContent},
		{http.MethodHead, "/sandbox/auth-language.js", http.StatusNoContent},
		{http.MethodPost, "/sandbox/auth-language.js", http.StatusUnauthorized},
		{http.MethodGet, "/sandbox/auth-language.js/other", http.StatusUnauthorized},
		{http.MethodPost, "/sandbox/devlab-arabic-regular.woff2", http.StatusUnauthorized},
		{http.MethodPost, "/sandbox/devlab-font-regular.woff2", http.StatusUnauthorized},
		{http.MethodGet, "/sandbox/devlab-font-regular.woff2/other", http.StatusUnauthorized},
		{http.MethodPost, "/sandbox/mim-logo.png", http.StatusUnauthorized},
		{http.MethodPost, "/sandbox/favicon.svg", http.StatusUnauthorized},
		{http.MethodPost, "/sandbox/favicon.ico", http.StatusUnauthorized},
		{http.MethodGet, "/sandbox/mim-logo.png/other", http.StatusUnauthorized},
		{http.MethodGet, "/sandbox/dist/app.js", http.StatusUnauthorized},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:8025"+tc.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s returned %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestLocalSignInRateLimitAndSecureOrigin(t *testing.T) {
	manager, err := NewLocal("https://sandbox.example", "/", func(context.Context, string, string) (Principal, error) {
		return Principal{}, errors.New("invalid")
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.NotFoundHandler())
	remote := httptest.NewRequest(http.MethodGet, "http://sandbox.example/auth/login", nil)
	remote.RemoteAddr = "203.0.113.5:1234"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, remote)
	if w.Code != http.StatusForbidden {
		t.Fatal("remote plaintext sign-in was allowed")
	}
	for i := 0; i < 11; i++ {
		form := url.Values{"username": {"alice"}, "password": {"invalid-password"}}
		r := httptest.NewRequest(http.MethodPost, "https://sandbox.example/auth/login", strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "https://sandbox.example")
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if i < 10 && w.Code != http.StatusUnauthorized || i == 10 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("sign-in attempt %d returned %d", i, w.Code)
		}
	}
	if _, err := NewLocal("http://sandbox.example", "/", manager.localLogin, manager.localValidate); err == nil {
		t.Fatal("insecure remote public URL was accepted")
	}
}
