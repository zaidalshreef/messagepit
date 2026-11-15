package websession

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func rateLimitLoginRequest(handler http.Handler, peer, username, forwarded string) int {
	form := url.Values{"username": {username}, "password": {"synthetic-password"}}
	r := httptest.NewRequest(http.MethodPost, "https://devlab.example/auth/login", strings.NewReader(form.Encode()))
	r.RemoteAddr = peer
	r.Header.Set("Origin", "https://devlab.example")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-Forwarded-For", forwarded)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w.Code
}

func TestLocalSignInDirectPeerIsolationAndRecovery(t *testing.T) {
	manager, err := NewLocal("https://devlab.example", "/", func(context.Context, string, string) (Principal, error) {
		return Principal{}, errors.New("invalid credentials")
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.NotFoundHandler())
	for i := 0; i < 10; i++ {
		if got := rateLimitLoginRequest(handler, "192.0.2.10:1234", "first-user", fmt.Sprintf("198.51.100.%d", i+1)); got != http.StatusUnauthorized {
			t.Fatalf("initial attempt %d returned %d", i+1, got)
		}
	}
	if got := rateLimitLoginRequest(handler, "192.0.2.10:5678", "other-user", "198.51.100.99"); got != http.StatusTooManyRequests {
		t.Fatalf("changing the port, username and forwarded address bypassed the direct-peer limit: %d", got)
	}
	if got := rateLimitLoginRequest(handler, "[2001:db8::1]:1234", "other-user", "192.0.2.10"); got != http.StatusUnauthorized {
		t.Fatalf("a different direct peer did not have an independent limit: %d", got)
	}
	time.Sleep(3200 * time.Millisecond)
	if got := rateLimitLoginRequest(handler, "192.0.2.10:1234", "first-user", ""); got != http.StatusUnauthorized {
		t.Fatalf("rate-limited peer did not recover: %d", got)
	}
}

func TestLocalSignInConcurrentPasswordChecksRecover(t *testing.T) {
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	manager, err := NewLocal("https://devlab.example", "/", func(context.Context, string, string) (Principal, error) {
		entered <- struct{}{}
		<-release
		return Principal{}, errors.New("invalid credentials")
	}, func(context.Context, Principal) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Wrap(http.NotFoundHandler())
	results := make(chan int, 4)
	for i := 0; i < 4; i++ {
		go func(i int) {
			results <- rateLimitLoginRequest(handler, fmt.Sprintf("192.0.2.%d:1234", i+1), "user", "")
		}(i)
	}
	for i := 0; i < 4; i++ {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("password checks did not start")
		}
	}
	if got := rateLimitLoginRequest(handler, "192.0.2.99:1234", "user", ""); got != http.StatusTooManyRequests {
		t.Fatalf("excess concurrent password check returned %d", got)
	}
	releaseOnce.Do(func() { close(release) })
	for i := 0; i < 4; i++ {
		if got := <-results; got != http.StatusUnauthorized {
			t.Fatalf("completed password check returned %d", got)
		}
	}
	if got := rateLimitLoginRequest(handler, "192.0.2.99:1234", "user", ""); got != http.StatusUnauthorized {
		t.Fatalf("password-check capacity did not recover: %d", got)
	}
}
