package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCatalogProviderTransportChoices(t *testing.T) {
	for _, tc := range []struct {
		name, kind, baseURL, option string
		valid                       bool
	}{
		{"API HTTPS", "api", "https://model.example/v1", "", true},
		{"local HTTPS on another host", "local", "https://model.example/v1", "", true},
		{"local HTTP loopback", "local", "http://127.0.0.1:11434/v1", "", true},
		{"API remote HTTP disabled", "api", "http://model.example/v1", "", false},
		{"local remote HTTP disabled", "local", "http://model.example/v1", "", false},
		{"API remote HTTP enabled", "api", "http://model.example/v1", `,"allow_insecure_http":true`, true},
		{"local remote HTTP enabled", "local", "http://host.docker.internal:11434/v1", `,"allow_insecure_http":true`, true},
		{"other scheme disabled", "api", "ftp://model.example/v1", `,"allow_insecure_http":true`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document := fmt.Sprintf(`{"providers":[{"id":"test","name":"Test","type":%q,"base_url":%q%s,"models":[{"id":"model"}]}]}`, tc.kind, tc.baseURL, tc.option)
			catalog, err := LoadCatalog(writeCatalog(t, document), Config{}, nil)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if tc.valid {
				selected, ok := catalog.Select("test", "model")
				if !ok || selected.BaseURL != tc.baseURL {
					t.Fatal("approved provider did not retain its destination")
				}
				if selected.AllowInsecureHTTP != strings.Contains(tc.option, `"allow_insecure_http":true`) {
					t.Fatal("approved provider did not retain its HTTP setting")
				}
			}
		})
	}
}

func TestSingleModelRemoteHTTPIsExplicit(t *testing.T) {
	legacy := Config{BaseURL: "http://model.example/v1", Model: "synthetic"}
	if _, err := LoadCatalog("", legacy, nil); err == nil {
		t.Fatal("remote HTTP was accepted without an explicit setting")
	}
	legacy.AllowInsecureHTTP = true
	catalog, err := LoadCatalog("", legacy, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected, ok := catalog.Select("", "")
	if !ok || selected != legacy {
		t.Fatal("single-model HTTP setting was not preserved")
	}
	if _, err := LoadCatalog("", Config{AllowInsecureHTTP: true}, nil); err == nil {
		t.Fatal("HTTP setting without a provider was silently ignored")
	}
}

func TestHTTPOptInKeepsHTTPSCertificateVerification(t *testing.T) {
	var called atomic.Bool
	provider := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called.Store(true)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"synthetic"}}]}`))
	}))
	provider.Config.ErrorLog = log.New(io.Discard, "", 0)
	provider.StartTLS()
	defer provider.Close()
	_, err := Summarize(context.Background(), Config{BaseURL: provider.URL + "/v1", Model: "test", AllowInsecureHTTP: true}, "sms", "synthetic")
	if !errors.Is(err, ErrUnavailable) || called.Load() {
		t.Fatal("untrusted HTTPS provider was accepted")
	}
}
