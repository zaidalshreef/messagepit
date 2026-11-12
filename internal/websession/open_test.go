package websession

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenWorkspaceCreatesSeparateNotificationDeviceSessions(t *testing.T) {
	manager := NewOpen("/")
	t.Cleanup(func() {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		for _, session := range manager.sessions {
			session.cancel()
		}
	})
	var lifetime context.Context
	handler := manager.WrapOpen(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := CurrentPrincipal(r.Context())
		if !ok || principal.Issuer != OpenIssuer || !principal.Admin {
			t.Error("open workspace did not provide its anonymous identity")
		}
		lifetime = Lifetime(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	request := func(method, target, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, nil)
		r.Header.Set("Origin", origin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	base := "http://devlab.example"
	path := "/api/v1/environments/test/otp-notifications"
	if w := request(http.MethodGet, base+"/api/v1/me", "", nil); w.Code != http.StatusNoContent || lifetime != nil || len(w.Result().Cookies()) != 0 {
		t.Fatal("ordinary open requests should not create a device session")
	}
	first := request(http.MethodGet, base+path, "", nil)
	if first.Code != http.StatusNoContent || lifetime == nil || len(first.Result().Cookies()) != 1 {
		t.Fatal("first device did not receive a notification session")
	}
	firstLifetime, firstCookie := lifetime, first.Result().Cookies()[0]
	if firstCookie.Secure || !firstCookie.HttpOnly || firstCookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("HTTP notification cookie has unexpected attributes")
	}
	if w := request(http.MethodGet, base+path, "", firstCookie); w.Code != http.StatusNoContent || lifetime != firstLifetime {
		t.Fatal("device did not keep its notification session")
	}
	second := request(http.MethodGet, base+path, "", nil)
	if second.Code != http.StatusNoContent || lifetime == nil || lifetime == firstLifetime {
		t.Fatal("two devices shared a notification session")
	}
	if w := request(http.MethodPost, base+path, "http://other.example", firstCookie); w.Code != http.StatusForbidden {
		t.Fatal("cross-origin notification mutation was accepted")
	}
	if w := request(http.MethodPost, base+path, base, firstCookie); w.Code != http.StatusNoContent || lifetime != firstLifetime {
		t.Fatal("same-origin notification mutation was rejected")
	}
	secure := request(http.MethodGet, "https://devlab.example"+path, "", nil)
	if len(secure.Result().Cookies()) != 1 || !secure.Result().Cookies()[0].Secure {
		t.Fatal("HTTPS notification cookie was not marked Secure")
	}
}
