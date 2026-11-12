package config

import (
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureTLSConfiguration(t *testing.T) {
	resetAuthentication(t)
	oldCert, oldKey := CaptureTLSCert, CaptureTLSKey
	t.Cleanup(func() { CaptureTLSCert, CaptureTLSKey = oldCert, oldKey })
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	pair := fixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, cert, key string
		valid           bool
	}{
		{"none", "", "", true},
		{"certificate only", certPath, "", false},
		{"key only", "", keyPath, false},
		{"missing certificate", filepath.Join(dir, "missing"), keyPath, false},
		{"invalid key", certPath, certPath, false},
		{"valid pair", certPath, keyPath, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			CaptureTLSCert, CaptureTLSKey = tc.cert, tc.key
			err := VerifyConfig()
			if (err == nil) != tc.valid {
				t.Fatalf("configuration validity = %v; error = %v", tc.valid, err)
			}
		})
	}
}
