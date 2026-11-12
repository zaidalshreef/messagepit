package websession

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
)

func TestDocumentationAccessForLocalUsers(t *testing.T) {
	for _, root := range []string{"/", "/sandbox/"} {
		t.Run(root, func(t *testing.T) {
			const origin = "http://127.0.0.1:8025"
			manager, err := NewLocal(origin, root, func(context.Context, string, string) (Principal, error) {
				return Principal{Issuer: LocalIssuer, Subject: "alice"}, nil
			}, func(context.Context, Principal) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			manager.SetTokenValidator(func(_ context.Context, token string) (ServicePrincipal, error) {
				if token != "synthetic" {
					return ServicePrincipal{}, errors.New("invalid")
				}
				return ServicePrincipal{EnvironmentID: "env", Role: access.Viewer}, nil
			})
			handler := manager.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			form := url.Values{"username": {"alice"}, "password": {"synthetic-test-password"}}
			login := httptest.NewRequest(http.MethodPost, origin+root+"auth/login", strings.NewReader(form.Encode()))
			login.RemoteAddr = "127.0.0.1:1234"
			login.Header.Set("Origin", origin)
			login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			loginResult := httptest.NewRecorder()
			handler.ServeHTTP(loginResult, login)
			if loginResult.Code != http.StatusSeeOther || len(loginResult.Result().Cookies()) == 0 {
				t.Fatalf("login returned %d without a session", loginResult.Code)
			}
			cookie := loginResult.Result().Cookies()[0]
			request := func(method, path string, authenticated, bearer bool) int {
				t.Helper()
				r := httptest.NewRequest(method, origin+root+path, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Origin", origin)
				if authenticated {
					r.AddCookie(cookie)
				}
				if bearer {
					r.Header.Set("Authorization", "Bearer synthetic")
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				return w.Code
			}
			for _, path := range []string{"api/v1/", "api/v1/index.html", "api/v1/swagger.json"} {
				for _, method := range []string{http.MethodGet, http.MethodHead} {
					if got := request(method, path, true, false); got != http.StatusNoContent {
						t.Errorf("signed-in member %s %s returned %d", method, path, got)
					}
				}
				if got := request(http.MethodPost, path, true, false); got != http.StatusForbidden {
					t.Errorf("member POST %s returned %d", path, got)
				}
				if got := request(http.MethodGet, path, false, false); got != http.StatusUnauthorized {
					t.Errorf("anonymous GET %s returned %d", path, got)
				}
				if got := request(http.MethodGet, path, false, true); got != http.StatusUnauthorized {
					t.Errorf("service token GET %s returned %d", path, got)
				}
			}
			for _, path := range []string{"api/v1/messages", "api/v1/swagger.json/extra", "api/v1/sms/messages", "api/events"} {
				if got := request(http.MethodGet, path, true, false); got != http.StatusForbidden {
					t.Errorf("member reached restricted %s: %d", path, got)
				}
			}
		})
	}
}
