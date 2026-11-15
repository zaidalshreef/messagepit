package websession

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/internal/transport"
	"golang.org/x/time/rate"
)

// LocalIssuer keeps local user grants separate from external identity providers.
const LocalIssuer = "messagepit:local"

type LocalLogin func(context.Context, string, string) (Principal, error)
type LocalValidate func(context.Context, Principal) bool

type localAttempt struct {
	limiter *rate.Limiter
	last    time.Time
}

// ValidateLocalConfig validates the public origin and webroot for local sign-in.
func ValidateLocalConfig(publicURL, webroot string) error {
	return ValidateLocalConfigWithHTTP(publicURL, webroot, false)
}

// ValidateLocalConfigWithHTTP permits an HTTP public origin when configured.
func ValidateLocalConfigWithHTTP(publicURL, webroot string, allowInsecureHTTP bool) error {
	if _, err := secureOrigin(publicURL, allowInsecureHTTP); err != nil {
		return fmt.Errorf("local authentication public URL: %w", err)
	}
	if !strings.HasPrefix(webroot, "/") || !strings.HasSuffix(webroot, "/") || strings.HasPrefix(webroot, "//") {
		return errors.New("local authentication requires a normalized webroot")
	}
	return nil
}

// NewLocal creates a session manager with a local password boundary.
func NewLocal(publicURL, webroot string, login LocalLogin, validate LocalValidate) (*Manager, error) {
	return NewLocalWithHTTP(publicURL, webroot, login, validate, false)
}

// NewLocalWithHTTP creates a local session manager with an optional HTTP mode.
func NewLocalWithHTTP(publicURL, webroot string, login LocalLogin, validate LocalValidate, allowInsecureHTTP bool) (*Manager, error) {
	if err := ValidateLocalConfigWithHTTP(publicURL, webroot, allowInsecureHTTP); err != nil {
		return nil, err
	}
	if login == nil || validate == nil {
		return nil, errors.New("local authentication requires account checks")
	}
	origin, _ := secureOrigin(publicURL, allowInsecureHTTP)
	return &Manager{
		webroot: webroot, origin: origin, secure: origin.Scheme == "https", allowInsecureHTTP: allowInsecureHTTP,
		localLogin: login, localValidate: validate, localAttempts: make(map[string]*localAttempt), loginSlots: make(chan struct{}, 4),
		sessions: make(map[[32]byte]*session),
	}, nil
}

// allowLocalAttempt bounds password verification per direct client and in total.
// Forwarded headers are deliberately not trusted.
func (m *Manager) allowLocalAttempt(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = "unknown"
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	attempt := m.localAttempts[host]
	if attempt == nil {
		if len(m.localAttempts) >= maxEntries {
			for key, entry := range m.localAttempts {
				if now.Sub(entry.last) > 10*time.Minute {
					delete(m.localAttempts, key)
				}
			}
			if len(m.localAttempts) >= maxEntries {
				return false
			}
		}
		attempt = &localAttempt{limiter: rate.NewLimiter(rate.Every(3*time.Second), 10)}
		m.localAttempts[host] = attempt
	}
	attempt.last = now
	return attempt.limiter.Allow()
}

func (m *Manager) localReturnTo(raw string) string {
	target := m.safeReturnTo(raw)
	if target == m.webroot {
		return m.webroot + "workspace"
	}
	return target
}

func (m *Manager) handleLocalLogin(w http.ResponseWriter, r *http.Request) {
	if !transport.CredentialsAllowed(r, m.allowInsecureHTTP) {
		http.Error(w, "Secure connection required", http.StatusForbidden)
		return
	}
	returnTo := m.localReturnTo(r.URL.Query().Get("return_to"))
	switch r.Method {
	case http.MethodGet:
		m.localLoginPage(w, http.StatusOK, returnTo, false)
		return
	case http.MethodPost:
		if !m.sameOrigin(r) {
			http.Error(w, "Invalid origin", http.StatusForbidden)
			return
		}
		if !m.allowLocalAttempt(r) {
			http.Error(w, "Too many sign-in attempts; try again later", http.StatusTooManyRequests)
			return
		}
		select {
		case m.loginSlots <- struct{}{}:
			defer func() { <-m.loginSlots }()
		default:
			http.Error(w, "Too many sign-in attempts; try again later", http.StatusTooManyRequests)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil || len(r.PostForm["username"]) != 1 || len(r.PostForm["password"]) != 1 || len(r.PostForm["return_to"]) > 1 {
			http.Error(w, "Invalid sign-in request", http.StatusBadRequest)
			return
		}
		returnTo = m.localReturnTo(r.PostForm.Get("return_to"))
		principal, err := m.localLogin(r.Context(), r.PostForm.Get("username"), r.PostForm.Get("password"))
		if err != nil {
			m.localLoginPage(w, http.StatusUnauthorized, returnTo, true)
			return
		}
		m.startSession(w, r, principal, time.Now().Add(sessionLife), returnTo)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (m *Manager) localLoginPage(w http.ResponseWriter, status int, returnTo string, failed bool) {
	nonce, err := randomToken()
	if err != nil {
		http.Error(w, "Unable to display sign-in", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A no-referrer policy makes browsers send Origin: null on form POSTs,
	// preventing the same-origin CSRF check from accepting the login form.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; img-src 'self'; font-src 'self'; manifest-src 'self'; script-src 'nonce-%s'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'", nonce))
	w.WriteHeader(status)
	message := ""
	if failed {
		message = `<p class="error" role="alert" data-auth-text="Invalid username or password.">Invalid username or password.</p>`
	}
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title data-auth-text="Sign in · MIM DevLab">Sign in · MIM DevLab</title><meta name="theme-color" content="#f5f7f6"><link rel="shortcut icon" href="%s"><link rel="icon" href="%s" type="image/svg+xml"><link rel="manifest" href="%s"><link rel="apple-touch-icon" href="%s"><script src="%s" nonce="%s"></script><script src="%s" nonce="%s"></script><style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;background:#f5f5f8;color:#252133;font:16px "IBM Plex Sans",system-ui,sans-serif}
header{background:#fff;border-bottom:1px solid #e5e4ea;padding:1rem clamp(1rem,4vw,3rem)}
header img{display:block;width:160px;height:auto}main{width:min(100%%,1100px);margin:0 auto;padding:clamp(2rem,8vh,6rem) 1.25rem;display:grid;grid-template-columns:1fr minmax(300px,420px);gap:1.25rem;align-items:stretch}
.intro{display:flex;flex-direction:column;justify-content:center;min-height:480px;padding:clamp(2rem,5vw,4rem);border-radius:14px;background:#2e233d;color:#fff}.intro h1{font-size:clamp(2.2rem,4vw,3.25rem);line-height:1.1;margin:0 0 1rem;letter-spacing:-.03em}.intro h1::before{content:"";display:block;width:3rem;height:4px;margin-bottom:2rem;border-radius:4px;background:#66ded0}.intro p{max-width:30rem;color:#e5deea;line-height:1.65;margin:0}
.channels{display:flex;flex-wrap:wrap;gap:.5rem;margin-top:2rem}.channels span{background:#51415e;border-radius:99px;padding:.4rem .8rem;font-size:.85rem;color:#fff}
.form-panel{display:flex;flex-direction:column;justify-content:center;background:#fff;border:1px solid #e5e4ea;border-radius:14px;padding:clamp(1.5rem,4vw,2.75rem)}h2{font-size:1.5rem;letter-spacing:-.025em;margin:0 0 .5rem}.form-panel p{color:#666477;line-height:1.5;margin:0 0 1.4rem;font-size:.9rem}
label{display:block;font-weight:600;font-size:.9rem;margin:1rem 0 .45rem}input,button{width:100%%;font:inherit;padding:.8rem;border-radius:8px}input{border:1px solid #b8b4c0;background:#fff;color:#252133}
button{margin-top:1.5rem;border:0;background:#413258;color:#fff;font-weight:600;cursor:pointer}button:hover{background:#32244b}button:focus-visible,input:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}.form-panel .error{color:#a21c24;margin:0 0 1rem}.note{margin-top:1.25rem!important;margin-bottom:0!important;font-size:.8rem!important}
@media(max-width:700px){main{grid-template-columns:1fr;gap:1rem;padding-top:1.25rem}.intro{min-height:0;padding:2rem}.intro h1{font-size:2rem}.intro h1::before{margin-bottom:1.25rem}.channels{margin-top:1.25rem}}
</style>%s%s</head><body><header><a class="auth-brand" href="%s"><img src="%s" alt=""><span><strong dir="ltr">MIM DevLab</strong><small data-auth-text="Developer workspace">Developer workspace</small></span></a><div class="auth-controls">%s%s</div></header>
<main><section class="intro"><h1><bdi dir="ltr">MIM DevLab</bdi></h1><p data-auth-text="Capture and test messaging workflows in one developer workspace.">Capture and test messaging workflows in one developer workspace.</p><div class="channels" aria-label="Supported channels" data-auth-label="Supported channels"><span data-auth-text="Email">Email</span><span data-auth-text="SMS">SMS</span><span data-auth-text="Webhooks">Webhooks</span></div></section>
<section class="form-panel" aria-labelledby="sign-in-title"><h2 id="sign-in-title" data-auth-text="Sign in">Sign in</h2><p data-auth-text="Use your local account to continue.">Use your local account to continue.</p>%s<form method="post" action="%s"><input type="hidden" name="return_to" value="%s"><label for="username" data-auth-text="Username">Username</label><input id="username" name="username" autocomplete="username" required maxlength="64" dir="ltr" autocapitalize="none" spellcheck="false"><label for="password" data-auth-text="Password">Password</label><input id="password" name="password" type="password" autocomplete="current-password" required maxlength="72"><button type="submit" data-auth-text="Sign in">Sign in</button></form><p class="note" data-auth-text="Work within your authorized projects and environments.">Work within your authorized projects and environments.</p></section></main></body></html>`, html.EscapeString(m.webroot+"favicon.ico?dev"), html.EscapeString(m.webroot+"favicon.svg?dev"), html.EscapeString(m.webroot+"manifest.webmanifest"), html.EscapeString(m.webroot+"pwa-icon-192.png?dev"), html.EscapeString(m.webroot+"theme.js?dev"), html.EscapeString(nonce), html.EscapeString(m.webroot+"auth-language.js?dev"), html.EscapeString(nonce), authFontStyles, appearanceStyles, html.EscapeString(m.webroot+"auth/login"), html.EscapeString(m.webroot+"favicon.svg?dev"), appearanceControl, languageControl, message, html.EscapeString(m.webroot+"auth/login"), html.EscapeString(returnTo))
}
