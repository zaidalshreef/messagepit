package websession

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOptionalRemoteHTTPWithLocalAccounts(t *testing.T) {
	login := func(_ context.Context, username, password string) (Principal, error) {
		if username != "alice" || password != "test-password" {
			return Principal{}, errors.New("invalid credentials")
		}
		return Principal{Issuer: LocalIssuer, Subject: username, Admin: true}, nil
	}
	active := func(context.Context, Principal) bool { return true }
	if _, err := NewLocalWithHTTP("http://devlab.example", "/", login, active, false); err == nil {
		t.Fatal("remote HTTP was accepted without being enabled")
	}
	for _, invalid := range []string{"ftp://devlab.example", "http://devlab.example/path", "http://name@devlab.example"} {
		if _, err := NewLocalWithHTTP(invalid, "/", login, active, true); err == nil {
			t.Errorf("invalid origin accepted: %s", invalid)
		}
	}
	manager, err := NewLocalWithHTTP("http://devlab.example", "/", login, active, true)
	if err != nil {
		t.Fatal(err)
	}
	manager.SetTokenValidator(func(_ context.Context, token string) (ServicePrincipal, error) {
		if token != "test-token" {
			return ServicePrincipal{}, errors.New("invalid token")
		}
		return ServicePrincipal{EnvironmentID: "test-environment"}, nil
	})
	handler := manager.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	form := url.Values{"username": {"alice"}, "password": {"test-password"}}
	request := func(method, path, origin string, cookie *http.Cookie, bearer string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://devlab.example"+path, strings.NewReader(form.Encode()))
		r.RemoteAddr = "192.0.2.10:1234"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	signedIn := request(http.MethodPost, "/auth/login", "http://devlab.example", nil, "")
	if signedIn.Code != http.StatusSeeOther || len(signedIn.Result().Cookies()) != 1 {
		t.Fatalf("remote HTTP login returned %d", signedIn.Code)
	}
	cookie := signedIn.Result().Cookies()[0]
	if cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("HTTP session cookie has unexpected attributes")
	}
	if got := request(http.MethodGet, "/api/v1/me", "", cookie, "").Code; got != http.StatusNoContent {
		t.Errorf("remote HTTP session returned %d", got)
	}
	if got := request(http.MethodPost, "/api/v1/me", "http://attacker.example", cookie, "").Code; got != http.StatusForbidden {
		t.Errorf("cross-origin request returned %d", got)
	}
	if got := request(http.MethodPost, "/api/v1/me", "http://devlab.example", cookie, "").Code; got != http.StatusNoContent {
		t.Errorf("same-origin request returned %d", got)
	}
	if got := request(http.MethodGet, "/api/v1/environments/test", "", nil, "test-token").Code; got != http.StatusNoContent {
		t.Errorf("remote HTTP service token returned %d", got)
	}
	if got := request(http.MethodGet, "/api/v1/environments/test", "", nil, "wrong-token").Code; got != http.StatusUnauthorized {
		t.Errorf("invalid service token returned %d", got)
	}
}
