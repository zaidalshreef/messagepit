package server

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestCaptureTransportHTTPAndHTTPS(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	pair := fixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(t.TempDir(), "cert.pem")
	keyPath := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	oldCert, oldKey := config.CaptureTLSCert, config.CaptureTLSKey
	t.Cleanup(func() { config.CaptureTLSCert, config.CaptureTLSKey = oldCert, oldKey })
	for _, tc := range []struct {
		name, cert, key, scheme string
		client                  *http.Client
	}{
		{"http", "", "", "http", &http.Client{Timeout: 5 * time.Second}},
		{"https", certPath, keyPath, "https", fixture.Client()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.CaptureTLSCert, config.CaptureTLSKey = tc.cert, tc.key
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			app := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })}
			done := make(chan error, 1)
			go func() { done <- serveCapture(app, listener) }()
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if err := app.Shutdown(ctx); err != nil {
					t.Error(err)
				}
				if err := <-done; !errors.Is(err, http.ErrServerClosed) {
					t.Errorf("capture listener stopped: %v", err)
				}
			})
			response, err := tc.client.Get(tc.scheme + "://" + listener.Addr().String() + "/capture")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusAccepted {
				t.Fatalf("capture returned %d", response.StatusCode)
			}
			if tc.scheme == "https" && response.TLS == nil {
				t.Fatal("HTTPS response did not use TLS")
			}
		})
	}
}
