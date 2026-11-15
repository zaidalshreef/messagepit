package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestPWAAssetsRespectWebrootAndDoNotExposePrivateRoutes(t *testing.T) {
	oldRoot := config.Webroot
	t.Cleanup(func() { config.Webroot = oldRoot })
	for _, root := range []string{"/", "/sandbox/"} {
		t.Run(root, func(t *testing.T) {
			config.Webroot = root
			router := mux.NewRouter()
			registerPWARoutes(router)
			manager, err := websession.NewLocal("http://127.0.0.1:8025", root, func(context.Context, string, string) (websession.Principal, error) {
				return websession.Principal{}, errors.New("invalid")
			}, func(context.Context, websession.Principal) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			handler := manager.Wrap(router)
			request := func(method, path string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:8025"+path, nil))
				return w
			}
			manifest := request(http.MethodGet, root+"manifest.webmanifest")
			if manifest.Code != http.StatusOK || !strings.HasPrefix(manifest.Header().Get("Content-Type"), "application/manifest+json") || !strings.Contains(manifest.Header().Get("Cache-Control"), "no-store") {
				t.Fatalf("manifest response: %d, type %q, cache %q", manifest.Code, manifest.Header().Get("Content-Type"), manifest.Header().Get("Cache-Control"))
			}
			var data struct {
				Name     string                              `json:"name"`
				ID       string                              `json:"id"`
				Scope    string                              `json:"scope"`
				StartURL string                              `json:"start_url"`
				Display  string                              `json:"display"`
				Icons    []struct{ Src, Sizes, Type string } `json:"icons"`
			}
			if err := json.Unmarshal(manifest.Body.Bytes(), &data); err != nil {
				t.Fatal(err)
			}
			if data.Name != "MIM DevLab" || data.ID != root || data.Scope != root || data.StartURL != root || data.Display != "standalone" || len(data.Icons) != 2 {
				t.Fatalf("unexpected manifest: %+v", data)
			}
			for _, icon := range data.Icons {
				if !strings.HasSuffix(icon.Src, "?"+uiAssetRevision) {
					t.Fatalf("icon %q does not carry the asset revision", icon.Src)
				}
				w := request(http.MethodGet, icon.Src)
				if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || icon.Type != "image/png" {
					t.Fatalf("icon %q returned %d (%s)", icon.Src, w.Code, w.Header().Get("Content-Type"))
				}
				cfg, err := png.DecodeConfig(w.Body)
				if err != nil || !((cfg.Width == 192 && cfg.Height == 192 && icon.Sizes == "192x192") || (cfg.Width == 512 && cfg.Height == 512 && icon.Sizes == "512x512")) {
					t.Fatalf("invalid icon %q: %dx%d, %v", icon.Src, cfg.Width, cfg.Height, err)
				}
			}
			worker := request(http.MethodGet, root+"service-worker.js")
			if worker.Code != http.StatusOK || !strings.HasPrefix(worker.Header().Get("Content-Type"), "application/javascript") || strings.Contains(worker.Header().Get("Cache-Control"), "immutable") {
				t.Fatalf("worker response: %d, type %q, cache %q", worker.Code, worker.Header().Get("Content-Type"), worker.Header().Get("Cache-Control"))
			}
			if w := request(http.MethodPost, root+"service-worker.js"); w.Code != http.StatusUnauthorized {
				t.Fatalf("unsafe method returned %d", w.Code)
			}
			theme := request(http.MethodGet, root+"theme.js?dev")
			if theme.Code != http.StatusOK || !strings.HasPrefix(theme.Header().Get("Content-Type"), "application/javascript") || !strings.Contains(theme.Body.String(), "MIMDevLabTheme") {
				t.Fatalf("public appearance script returned %d", theme.Code)
			}
			if w := request(http.MethodPost, root+"theme.js"); w.Code != http.StatusUnauthorized {
				t.Fatalf("unsafe appearance script method returned %d", w.Code)
			}
			language := request(http.MethodGet, root+"auth-language.js?dev")
			if language.Code != http.StatusOK || !strings.HasPrefix(language.Header().Get("Content-Type"), "application/javascript") || !strings.Contains(language.Body.String(), "mim-devlab-locale") {
				t.Fatalf("public sign-in language script returned %d", language.Code)
			}
			for _, name := range []string{"devlab-arabic-regular.woff2", "devlab-arabic-semibold.woff2"} {
				asset := request(http.MethodGet, root+name)
				if asset.Code != http.StatusOK || asset.Header().Get("Content-Type") != "font/woff2" || asset.Body.Len() == 0 {
					t.Fatalf("public Arabic font %s returned %d", name, asset.Code)
				}
			}
			if w := request(http.MethodPost, root+"auth-language.js"); w.Code != http.StatusUnauthorized {
				t.Fatalf("unsafe language script method returned %d", w.Code)
			}
			if w := request(http.MethodGet, root+"api/v1/me"); w.Code != http.StatusUnauthorized {
				t.Fatalf("private API returned %d without a session", w.Code)
			}
		})
	}
}

func TestAPIDocumentationUsesVersionedAppearanceAssets(t *testing.T) {
	oldRoot, oldCSP := config.Webroot, config.ContentSecurityPolicy
	t.Cleanup(func() {
		config.Webroot, config.ContentSecurityPolicy = oldRoot, oldCSP
	})
	config.ContentSecurityPolicy = "default-src 'self'; script-src 'self';"
	for _, root := range []string{"/", "/sandbox/"} {
		t.Run(root, func(t *testing.T) {
			config.Webroot = root
			w := httptest.NewRecorder()
			middleWareFunc(embedController)(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+root+"api/v1/", nil))
			if w.Code != http.StatusOK {
				t.Fatalf("documentation returned %d", w.Code)
			}
			match := regexp.MustCompile(`script-src 'nonce-([^']+)'`).FindStringSubmatch(w.Header().Get("Content-Security-Policy"))
			if len(match) != 2 {
				t.Fatal("documentation response is missing its script nonce")
			}
			for _, asset := range []string{"../../theme.js", "../../dist/docs.js"} {
				expected := `src="` + asset + `?` + uiAssetRevision + `" nonce="` + match[1] + `"`
				if !strings.Contains(w.Body.String(), expected) {
					t.Errorf("documentation does not load %s with its revision and CSP nonce", asset)
				}
			}
			for _, asset := range []string{"../../favicon.ico", "../../favicon.svg", "../../messagepit.svg"} {
				if !strings.Contains(w.Body.String(), asset+"?"+uiAssetRevision) {
					t.Errorf("documentation does not use the current %s revision", asset)
				}
			}
		})
	}
}

func TestPWAIndexVersionsAssetsByContent(t *testing.T) {
	oldRoot, oldVersion, oldManager := config.Webroot, config.Version, sessionManager
	t.Cleanup(func() { config.Webroot, config.Version, sessionManager = oldRoot, oldVersion, oldManager })
	config.Webroot, config.Version, sessionManager = "/sandbox/", "dev", nil
	hash := sha256.New()
	for _, name := range []string{"ui/dist/app.js", "ui/dist/app.css", "ui/dist/docs.js", "ui/theme.js", "ui/favicon.svg", "ui/favicon.ico", "ui/messagepit.svg", "ui/notification.png", "ui/pwa-icon-192.png", "ui/pwa-icon-512.png"} {
		data, err := distFS.ReadFile(name)
		if err != nil {
			t.Skip("built UI assets are not present")
		}
		_, _ = hash.Write(data)
	}
	w := httptest.NewRecorder()
	index(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/sandbox/", nil))
	revision := fmt.Sprintf("%x", hash.Sum(nil)[:8])
	body := w.Body.String()
	if !strings.Contains(body, "/sandbox/dist/app.js?"+revision) || !strings.Contains(body, "/sandbox/dist/app.css?"+revision) || !strings.Contains(body, "/sandbox/theme.js?"+revision) || !strings.Contains(body, "/sandbox/favicon.svg?"+revision) || !strings.Contains(body, "/sandbox/favicon.ico?"+revision) || !strings.Contains(body, "/sandbox/pwa-icon-192.png?"+revision) || !strings.Contains(body, `data-asset-revision="`+revision+`"`) || !strings.Contains(body, `data-version="dev"`) {
		t.Fatal("index did not use a content-derived asset revision while preserving the app version")
	}
}
