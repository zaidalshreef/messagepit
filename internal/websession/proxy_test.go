package websession

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

func TestLocalSessionThroughTLSProxy(t *testing.T) {
	proxy := httptest.NewUnstartedServer(nil)
	origin := "https://" + proxy.Listener.Addr().String()
	manager, err := NewLocal(origin, "/sandbox/", func(_ context.Context, username, password string) (Principal, error) {
		if username != "alice" || password != "test-password" {
			return Principal{}, errors.New("invalid credentials")
		}
		return Principal{Issuer: LocalIssuer, Subject: username, Admin: true}, nil
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(manager.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	defer backend.Close()
	backendURL, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy.Config.Handler = httputil.NewSingleHostReverseProxy(backendURL)
	proxy.StartTLS()
	defer proxy.Close()

	client := proxy.Client() // Trusts only the synthetic test server certificate.
	if client.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify {
		t.Fatal("test client disabled TLS verification")
	}
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(method, path, requestOrigin, body string, cookie *http.Cookie) *http.Response {
		t.Helper()
		r, err := http.NewRequest(method, origin+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response
	}
	form := url.Values{"username": {"alice"}, "password": {"test-password"}, "return_to": {"/sandbox/projects"}}
	login := request(http.MethodPost, "/sandbox/auth/login", origin, form.Encode(), nil)
	if login.StatusCode != http.StatusSeeOther || login.Header.Get("Location") != "/sandbox/projects" {
		t.Fatalf("TLS proxy sign-in returned %d", login.StatusCode)
	}
	cookies := login.Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/sandbox/" {
		t.Fatal("TLS session cookie did not have the required protections")
	}
	if response := request(http.MethodGet, "/sandbox/api/v1/me", "", "", nil); response.StatusCode != http.StatusNoContent {
		t.Fatalf("TLS session was not accepted: %d", response.StatusCode)
	}
	for _, badOrigin := range []string{"", "null", "https://attacker.example"} {
		if response := request(http.MethodPost, "/sandbox/api/v1/me", badOrigin, "", nil); response.StatusCode != http.StatusForbidden {
			t.Errorf("origin %q was accepted: %d", badOrigin, response.StatusCode)
		}
	}
	if response := request(http.MethodPost, "/sandbox/api/v1/me", origin, "", nil); response.StatusCode != http.StatusNoContent {
		t.Fatalf("same-origin mutation was rejected: %d", response.StatusCode)
	}
	if response := request(http.MethodPost, "/sandbox/auth/logout", origin, "", nil); response.StatusCode != http.StatusNoContent {
		t.Fatalf("TLS proxy sign-out returned %d", response.StatusCode)
	}
	if response := request(http.MethodGet, "/sandbox/api/v1/me", "", "", cookies[0]); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed session after sign-out returned %d", response.StatusCode)
	}
}

func TestProxySignInLimitDoesNotTrustForwardedAddresses(t *testing.T) {
	manager, err := NewLocal("https://sandbox.example", "/", func(context.Context, string, string) (Principal, error) {
		return Principal{}, errors.New("invalid credentials")
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.NotFoundHandler())
	for i := 0; i < 11; i++ {
		form := url.Values{"username": {"alice"}, "password": {"invalid-password"}}
		r := httptest.NewRequest(http.MethodPost, "https://sandbox.example/auth/login", strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:1234" // One loopback proxy, regardless of forwarded client address.
		r.Header.Set("Origin", "https://sandbox.example")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i+1))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		want := http.StatusUnauthorized
		if i == 10 {
			want = http.StatusTooManyRequests
		}
		if w.Code != want {
			t.Fatalf("attempt %d returned %d, want %d", i+1, w.Code, want)
		}
	}
}
