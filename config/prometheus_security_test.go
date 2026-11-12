package config

import (
	"net"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/ai"
)

func TestSharedPrometheusRequiresLoopbackBinding(t *testing.T) {
	resetAuthentication(t)
	oldLocal, oldURL, oldPassword, oldDB, oldListen := LocalAuth, LocalPublicURL, LocalAdminPassword, Database, PrometheusListen
	oldAI, oldFile, oldCatalog := AI, AIProvidersFile, AICatalog
	t.Cleanup(func() {
		LocalAuth, LocalPublicURL, LocalAdminPassword, Database, PrometheusListen = oldLocal, oldURL, oldPassword, oldDB, oldListen
		AI, AIProvidersFile, AICatalog = oldAI, oldFile, oldCatalog
	})
	LocalPublicURL, LocalAdminPassword, Database = "http://127.0.0.1:8025", "", ""
	AI, AIProvidersFile = ai.Config{}, ""
	for _, tc := range []struct {
		name, listen  string
		shared, valid bool
	}{
		{"disabled", "", true, true},
		{"false", "false", true, true},
		{"integrated", "true", true, true},
		{"IPv4 loopback", "127.0.0.1:9090", true, true},
		{"IPv6 loopback", "[::1]:9090", true, true},
		{"wildcard IPv4", "0.0.0.0:9090", true, false},
		{"wildcard IPv6", "[::]:9090", true, false},
		{"unspecified host", ":9090", true, false},
		{"private address", "192.168.1.10:9090", true, false},
		{"loopback hostname", "localhost:9090", true, true},
		{"standalone wildcard", "0.0.0.0:9090", false, true},
		{"standalone hostname", "localhost:9090", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			LocalAuth, PrometheusListen = tc.shared, tc.listen
			err := VerifyConfig()
			if tc.valid && err != nil {
				t.Fatalf("configuration rejected: %v", err)
			}
			if !tc.valid && (err == nil || !strings.Contains(err.Error(), "[prometheus]")) {
				t.Fatalf("unsafe shared metrics binding accepted: %v", err)
			}
			if tc.shared && tc.valid && strings.Contains(tc.listen, ":") {
				host, _, err := net.SplitHostPort(PrometheusListen)
				if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
					t.Fatalf("shared metrics address was not pinned to loopback: %q", PrometheusListen)
				}
			}
		})
	}
}
