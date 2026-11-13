package websession

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OpenIssuer identifies the anonymous administrator in an open workspace.
const OpenIssuer = "messagepit:open"

// NewOpen creates device sessions for optional notifications without sign-in.
func NewOpen(webroot string) *Manager {
	return &Manager{webroot: webroot, sessions: make(map[[sha256.Size]byte]*session)}
}

// WrapOpen grants workspace access and creates a device session only for OTP settings.
func (m *Manager) WrapOpen(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal := Principal{Issuer: OpenIssuer, Subject: "open-workspace", Admin: true}
		ctx := WithPrincipal(r.Context(), principal)
		if strings.HasPrefix(r.URL.Path, m.webroot+"api/v1/environments/") && strings.HasSuffix(r.URL.Path, "/otp-notifications") {
			w.Header().Set("Cache-Control", "no-store")
			if !safeMethod(r.Method) && !RequestOriginMatches(r) {
				http.Error(w, "Invalid origin", http.StatusForbidden)
				return
			}
			s := m.currentSession(r)
			if s == nil {
				expires := time.Now().Add(sessionLife)
				value, created, err := m.createSession(principal, expires)
				if err != nil {
					http.Error(w, "Unable to create notification session", http.StatusServiceUnavailable)
					return
				}
				s = created
				http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: m.webroot, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLife.Seconds())})
			}
			ctx = context.WithValue(ctx, sessionKey{}, s)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequestOriginMatches reports whether an Origin header names this request's origin.
func RequestOriginMatches(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	if r.TLS != nil && origin.Scheme != "https" {
		return false
	}
	return originHost(origin) == originHost(&url.URL{Scheme: origin.Scheme, Host: r.Host})
}
