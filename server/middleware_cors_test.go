package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestMiddlewareConcurrentCORSRequests(t *testing.T) {
	handler := middleWareFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	start := make(chan struct{})
	var workers sync.WaitGroup
	for i := 0; i < 32; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			request := httptest.NewRequest(http.MethodGet, config.Webroot+"api/v1/", nil)
			request.Header.Set("Origin", "http://example.com")
			response := httptest.NewRecorder()
			handler(response, request)
			if response.Code != http.StatusNoContent || response.Header().Get("Access-Control-Allow-Origin") != "http://example.com" {
				t.Errorf("concurrent request: HTTP %d", response.Code)
			}
		}()
	}
	close(start)
	workers.Wait()
}

func TestMiddlewarePreviewCORSAtWebroots(t *testing.T) {
	oldRoot, oldOrigins, oldAllow := config.Webroot, corsAllowOrigins, AccessControlAllowOrigin
	t.Cleanup(func() { config.Webroot, corsAllowOrigins, AccessControlAllowOrigin = oldRoot, oldOrigins, oldAllow })
	corsAllowOrigins = map[string]bool{}
	for _, root := range []string{"/", "/sandbox/"} {
		config.Webroot = root
		handler := middleWareFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		for _, tc := range []struct {
			path string
			want int
		}{
			{root + "api/v1/", http.StatusForbidden},
			{root + "view/aB123.html", http.StatusForbidden},
			{root + "view/aB123-.html", http.StatusNoContent},
			{"/outside/view/aB123.html", http.StatusNoContent},
		} {
			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			request.Header.Set("Origin", "http://untrusted.invalid")
			response := httptest.NewRecorder()
			handler(response, request)
			if response.Code != tc.want {
				t.Errorf("root %q path %q: HTTP %d, want %d", root, tc.path, response.Code, tc.want)
			}
		}
	}
	AccessControlAllowOrigin = "https://app.example.test"
	setCORSOrigins()
	for _, root := range []string{"/", "/sandbox/"} {
		config.Webroot = root
		r := httptest.NewRequest(http.MethodOptions, root+"api/v1/environments/env/scheduled-email-batches/batch", nil)
		r.Host = "server.example.test"
		r.Header.Set("Origin", "https://app.example.test")
		r.Header.Set("Access-Control-Request-Method", http.MethodPatch)
		r.Header.Set("Access-Control-Request-Headers", "content-type")
		w := httptest.NewRecorder()
		apiRoutes().ServeHTTP(w, r)
		methods := strings.Split(strings.ReplaceAll(w.Header().Get("Access-Control-Allow-Methods"), " ", ""), ",")
		if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.test" || !slices.Contains(methods, http.MethodPatch) {
			t.Errorf("root %q: allowed PATCH preflight returned HTTP %d, origin %q, methods %q", root, w.Code, w.Header().Get("Access-Control-Allow-Origin"), w.Header().Get("Access-Control-Allow-Methods"))
		}
	}
}
