package apiv1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestAnalysisDestinationDisclosure(t *testing.T) {
	old := config.EnableSpamAssassin
	t.Cleanup(func() { config.EnableSpamAssassin = old })
	for _, tc := range []struct {
		name, configured, kind, address string
	}{
		{"disabled", "", "", ""},
		{"network", "analysis.internal:783", "network", "analysis.internal:783"},
		{"IPv6", "[2001:db8::1]:783", "network", "[2001:db8::1]:783"},
		{"IPv6 zone", "[fe80::1%en0]:783", "network", "[fe80::1%en0]:783"},
		{"service port", "analysis.internal:smtp", "network", "analysis.internal:smtp"},
		{"socket", "unix:/private/synthetic-secret/spamd.sock", "socket", ""},
		{"external", "postmark", "external", ""},
		{"credential-like", "user:synthetic-secret@analysis.internal:783", "unknown", ""},
		{"invalid host", "invalid\nsynthetic-secret:783", "unknown", ""},
		{"invalid port", "analysis.internal:99999", "unknown", ""},
		{"zero port", "analysis.internal:0", "unknown", ""},
		{"query", "analysis.internal:783?token=synthetic-secret", "unknown", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.EnableSpamAssassin = tc.configured
			w := httptest.NewRecorder()
			WebUIConfig(w, httptest.NewRequest(http.MethodGet, "/api/v1/webui", nil))
			var response struct {
				SpamAssassin            bool
				SpamAnalysisDestination struct{ Kind, Address string }
			}
			if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &response) != nil {
				t.Fatalf("configuration returned %d: %s", w.Code, w.Body.String())
			}
			if response.SpamAssassin != (tc.configured != "") || response.SpamAnalysisDestination.Kind != tc.kind || response.SpamAnalysisDestination.Address != tc.address {
				t.Fatalf("unexpected disclosure: %+v", response.SpamAnalysisDestination)
			}
			if strings.Contains(w.Body.String(), "synthetic-secret") || strings.Contains(strings.ToLower(w.Body.String()), "postmark") {
				t.Fatal("configuration exposed a sensitive value or reference-platform name")
			}
		})
	}
}
