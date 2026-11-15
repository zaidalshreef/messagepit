package websession

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/transport"
)

const (
	sessionCookie = "messagepit_session"
	sessionLife   = 8 * time.Hour
	maxEntries    = 4096
)

var errSessionCapacity = errors.New("too many active sessions")

type session struct {
	principal Principal
	expires   time.Time
	ctx       context.Context
	cancel    context.CancelFunc
}

type sessionKey struct{}
type principalKey struct{}
type serviceKey struct{}

// Principal identifies an authenticated user at a specific issuer.
type Principal struct {
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
	Admin   bool   `json:"admin"`
	// LocalVersion invalidates local sessions after a password change.
	LocalVersion int64 `json:"-"`
}

// WithPrincipal associates a verified identity with a request context.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// CurrentPrincipal returns the identity associated with a request, if present.
func CurrentPrincipal(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

// ServicePrincipal is an environment-scoped automated client.
type ServicePrincipal struct {
	ID            string
	EnvironmentID string
	Role          access.Role
}

// WithServicePrincipal associates a verified service token with a request.
func WithServicePrincipal(ctx context.Context, principal ServicePrincipal) context.Context {
	return context.WithValue(ctx, serviceKey{}, principal)
}

// CurrentServicePrincipal returns the authenticated service identity, if present.
func CurrentServicePrincipal(ctx context.Context) (ServicePrincipal, bool) {
	principal, ok := ctx.Value(serviceKey{}).(ServicePrincipal)
	return principal, ok
}

// Manager handles local sign-in and short-lived in-memory browser sessions.
type Manager struct {
	webroot           string
	origin            *url.URL
	secure            bool
	allowInsecureHTTP bool
	validateToken     func(context.Context, string) (ServicePrincipal, error)
	audit             func(Principal, string)
	localLogin        LocalLogin
	localValidate     LocalValidate
	localAttempts     map[string]*localAttempt
	loginSlots        chan struct{}

	mu       sync.Mutex
	sessions map[[sha256.Size]byte]*session
}

// SetTokenValidator configures service-token authentication before serving requests.
func (m *Manager) SetTokenValidator(validate func(context.Context, string) (ServicePrincipal, error)) {
	m.validateToken = validate
}

// SetAuditHook configures optional session event recording before serving requests.
func (m *Manager) SetAuditHook(hook func(Principal, string)) {
	m.audit = hook
}

// Wrap protects the UI and API, while leaving health and sign-in routes available.
func (m *Manager) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// Apply the same direct-transport boundary to existing sessions as to
		// sign-in and service tokens. Forwarded headers do not prove TLS.
		if _, err := r.Cookie(sessionCookie); err == nil && !transport.CredentialsAllowed(r, m.allowInsecureHTTP) {
			http.Error(w, "Secure connection required", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case m.webroot + "auth/login":
			m.handleLocalLogin(w, r)
			return
		case m.webroot + "auth/callback":
			http.NotFound(w, r)
			return
		case m.webroot + "auth/logout":
			m.logout(w, r)
			return
		case m.webroot + "auth/signed-out":
			m.signedOut(w, r)
			return
		case m.webroot + "livez", m.webroot + "readyz":
			next.ServeHTTP(w, r)
			return
		case m.webroot + "mim-logo.png", m.webroot + "favicon.svg", m.webroot + "favicon.ico", m.webroot + "theme.js", m.webroot + "auth-language.js", m.webroot + "manifest.webmanifest", m.webroot + "service-worker.js", m.webroot + "pwa-icon-192.png", m.webroot + "pwa-icon-512.png", m.webroot + "devlab-font-regular.woff2", m.webroot + "devlab-font-semibold.woff2", m.webroot + "devlab-arabic-regular.woff2", m.webroot + "devlab-arabic-semibold.woff2":
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
		}
		if value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			if m.validateToken == nil || !transport.CredentialsAllowed(r, m.allowInsecureHTTP) || !strings.HasPrefix(r.URL.Path, m.webroot+"api/v1/environments/") {
				http.Error(w, "Invalid service token", http.StatusUnauthorized)
				return
			}
			principal, err := m.validateToken(r.Context(), value)
			if err != nil {
				http.Error(w, "Invalid service token", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithServicePrincipal(r.Context(), principal)))
			return
		}

		s := m.currentSession(r)
		if s != nil && m.localValidate != nil && !m.localValidate(r.Context(), s.principal) {
			m.deleteSession(r)
			m.cookie(w, sessionCookie, "", -1, http.SameSiteStrictMode)
			s = nil
		}
		if s == nil {
			if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") && !strings.HasPrefix(r.URL.Path, m.webroot+"api/") {
				target := m.webroot + "auth/login?return_to=" + url.QueryEscape(r.URL.RequestURI())
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
			http.Error(w, "Authentication required", http.StatusUnauthorized)
			return
		}
		if (!safeMethod(r.Method) || strings.EqualFold(r.Header.Get("Upgrade"), "websocket")) && !m.sameOrigin(r) {
			http.Error(w, "Invalid origin", http.StatusForbidden)
			return
		}
		if !s.principal.Admin && !m.memberPath(r.Method, r.URL.Path) {
			if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") && !strings.HasPrefix(r.URL.Path, m.webroot+"api/") {
				http.Redirect(w, r, m.webroot+"workspace", http.StatusFound)
				return
			}
			http.Error(w, "Access to the shared mailbox is restricted", http.StatusForbidden)
			return
		}
		ctx := context.WithValue(r.Context(), sessionKey{}, s)
		next.ServeHTTP(w, r.WithContext(WithPrincipal(ctx, s.principal)))
	})
}

func (m *Manager) memberPath(method, path string) bool {
	root := m.webroot
	if method == http.MethodGet || method == http.MethodHead {
		if path == root+"api/v1/" || path == root+"api/v1/index.html" || path == root+"api/v1/swagger.json" {
			return true
		}
		if path == root+"workspace" || path == root+"settings" || path == root+"settings/projects" || path == root+"settings/accounts" {
			return true
		}
	}
	if path == root+"groups" || path == root+"projects" || path == root+"api/v1/me" || path == root+"api/v1/local-password" || strings.HasPrefix(path, root+"dist/") {
		return true
	}
	for _, name := range []string{"favicon.ico", "favicon.svg", "messagepit.svg", "notification.png"} {
		if path == root+name {
			return true
		}
	}
	for _, base := range []string{root + "api/v1/groups", root + "api/v1/projects", root + "api/v1/environments"} {
		if path == base || strings.HasPrefix(path, base+"/") {
			return true
		}
	}
	return false
}

// Lifetime returns the authenticated session's cancellation context, if any.
func Lifetime(ctx context.Context) context.Context {
	if s, ok := ctx.Value(sessionKey{}).(*session); ok {
		return s.ctx
	}
	return nil
}

func (m *Manager) startSession(w http.ResponseWriter, r *http.Request, principal Principal, expires time.Time, returnTo string) {
	value, _, err := m.createSession(principal, expires)
	if err != nil {
		if errors.Is(err, errSessionCapacity) {
			http.Error(w, "Too many active sessions", http.StatusServiceUnavailable)
		} else {
			http.Error(w, "Unable to create session", http.StatusInternalServerError)
		}
		return
	}
	if m.audit != nil {
		m.audit(principal, "session.login")
	}
	age := max(1, int(time.Until(expires).Seconds()))
	m.cookie(w, sessionCookie, value, age, http.SameSiteStrictMode)
	http.Redirect(w, r, returnTo, http.StatusSeeOther)
}

func (m *Manager) createSession(principal Principal, expires time.Time) (string, *session, error) {
	value, err := randomToken()
	if err != nil {
		return "", nil, err
	}
	now := time.Now()
	lifetime, stop := context.WithDeadline(context.Background(), expires)
	m.mu.Lock()
	m.prune(now)
	if len(m.sessions) >= maxEntries {
		m.mu.Unlock()
		stop()
		return "", nil, errSessionCapacity
	}
	s := &session{
		principal: principal,
		expires:   expires, ctx: lifetime, cancel: stop,
	}
	m.sessions[sha256.Sum256([]byte(value))] = s
	m.mu.Unlock()
	return value, s, nil
}

func (m *Manager) deleteSession(r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		key := sha256.Sum256([]byte(cookie.Value))
		m.mu.Lock()
		if s := m.sessions[key]; s != nil {
			s.cancel()
			delete(m.sessions, key)
		}
		m.mu.Unlock()
	}
}

func (m *Manager) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !m.sameOrigin(r) {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	var principal *Principal
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		key := sha256.Sum256([]byte(cookie.Value))
		m.mu.Lock()
		if s := m.sessions[key]; s != nil {
			p := s.principal
			principal = &p
			s.cancel()
			delete(m.sessions, key)
		}
		m.mu.Unlock()
	}
	if principal != nil && m.audit != nil {
		m.audit(*principal, "session.logout")
	}
	m.cookie(w, sessionCookie, "", -1, http.SameSiteStrictMode)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Manager) signedOut(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	nonce, err := randomToken()
	if err != nil {
		http.Error(w, "Unable to display signed-out page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; img-src 'self'; font-src 'self'; script-src 'nonce-%s'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'", nonce))
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title data-auth-text="Signed out · MIM DevLab">Signed out · MIM DevLab</title><link rel="shortcut icon" href="%s"><link rel="icon" href="%s" type="image/svg+xml"><script src="%s" nonce="%s"></script><script src="%s" nonce="%s"></script><style>
*{box-sizing:border-box}body{margin:0;background:#f6f6f7;color:#1a1a1a;font:16px "IBM Plex Sans",system-ui,sans-serif}header{background:#fff;border-bottom:1px solid #e6e6e6;padding:1rem clamp(1rem,4vw,3rem)}header img{display:block;width:160px;height:auto}main{max-width:480px;margin:clamp(3rem,12vh,7rem) auto;padding:2rem;background:#fff;border:1px solid #e1e1e5;border-radius:12px}h1{margin:0 0 .5rem;font-size:1.5rem}p{color:#5c5c64;line-height:1.5}main a{display:inline-block;margin-top:1rem;padding:.7rem 1.1rem;border-radius:7px;background:#413258;color:#fff;text-decoration:none;font-weight:600}a:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}@media(max-width:520px){main{margin:2rem 1rem}}
</style>%s%s</head><body><header><a class="auth-brand" href="%s"><img src="%s" alt=""><span><strong dir="ltr">MIM DevLab</strong><small data-auth-text="Developer workspace">Developer workspace</small></span></a><div class="auth-controls">%s%s</div></header><main class="signed-out-panel"><h1 data-auth-text="Signed out">Signed out</h1><p data-auth-text="You have signed out of MIM DevLab.">You have signed out of MIM DevLab.</p><a href="%s" data-auth-text="Sign in">Sign in</a></main></body></html>`, html.EscapeString(m.webroot+"favicon.ico?dev"), html.EscapeString(m.webroot+"favicon.svg?dev"), html.EscapeString(m.webroot+"theme.js?dev"), html.EscapeString(nonce), html.EscapeString(m.webroot+"auth-language.js?dev"), html.EscapeString(nonce), authFontStyles, appearanceStyles, html.EscapeString(m.webroot+"auth/login"), html.EscapeString(m.webroot+"favicon.svg?dev"), appearanceControl, languageControl, html.EscapeString(m.webroot+"auth/login"))
}

func (m *Manager) currentSession(r *http.Request) *session {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	key := sha256.Sum256([]byte(cookie.Value))
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[key]
	if s != nil && !time.Now().Before(s.expires) {
		s.cancel()
		delete(m.sessions, key)
		return nil
	}
	return s
}

// prune must be called with m.mu held.
func (m *Manager) prune(now time.Time) {
	for key, s := range m.sessions {
		if !now.Before(s.expires) {
			s.cancel()
			delete(m.sessions, key)
		}
	}
}

func (m *Manager) cookie(w http.ResponseWriter, name, value string, age int, site http.SameSite) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: m.webroot, HttpOnly: true, Secure: m.secure, SameSite: site, MaxAge: age})
}

func (m *Manager) sameOrigin(r *http.Request) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return strings.EqualFold(u.Scheme, m.origin.Scheme) && originHost(u) == originHost(m.origin)
}

func originHost(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (m *Manager) safeReturnTo(raw string) string {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(raw, "//") || strings.Contains(u.Path, "\\") || !strings.HasPrefix(u.Path, m.webroot) || strings.HasPrefix(u.Path, m.webroot+"auth/") {
		return m.webroot
	}
	cleanPath := path.Clean(u.Path)
	if cleanPath != "/" && strings.HasSuffix(u.Path, "/") {
		cleanPath += "/"
	}
	if cleanPath != u.Path {
		return m.webroot
	}
	return u.RequestURI()
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func randomToken() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}
