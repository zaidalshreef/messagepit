package smtpd

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/textproto"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func startTLSServer(t *testing.T, srv *Server) (*textproto.Conn, net.Conn, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if srv.TLSConfig == nil {
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	}
	srv.Hostname, srv.AppName, srv.DisableReverseDNS = "localhost", "synthetic", true
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = srv.Serve(listener); close(done) }()
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), 3*time.Second)
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("SMTP listener did not stop")
		}
	})
	client := textproto.NewConn(conn)
	if code, _, err := client.ReadResponse(0); err != nil || code != 220 {
		t.Fatalf("SMTP greeting = %d, %v", code, err)
	}
	return client, conn, roots
}

func smtpReply(t *testing.T, client *textproto.Conn, command string, want int) string {
	t.Helper()
	if err := client.PrintfLine("%s", command); err != nil {
		t.Fatalf("SMTP command write: %v", err)
	}
	code, message, err := client.ReadResponse(0)
	if err != nil || code != want {
		t.Fatalf("SMTP command %q returned %d, want %d: %v", strings.Fields(command)[0], code, want, err)
	}
	return message
}

func TestSTARTTLSResetsPreUpgradeSession(t *testing.T) {
	for _, requireAuth := range []bool{false, true} {
		t.Run(fmt.Sprintf("auth-required-%t", requireAuth), func(t *testing.T) {
			captures := make(chan observedEnvelope, 1)
			srv := &Server{
				XClientAllowed: []string{"127.0.0.1"}, AuthRequired: requireAuth,
				AuthMechs: map[string]bool{"PLAIN": true},
				AuthHandler: func(_ net.Addr, mechanism string, user, password, _ []byte) (bool, error) {
					return mechanism == "PLAIN" && (string(user) == "before" || string(user) == "after") && string(password) == "synthetic", nil
				},
				MsgIDHandler: func(_ net.Addr, from string, to []string, data []byte, user *string) (string, error) {
					identity := ""
					if user != nil {
						identity = *user
					}
					captures <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data), username: identity}
					return "synthetic-id", nil
				},
			}
			client, conn, roots := startTLSServer(t, srv)
			smtpReply(t, client, "EHLO before.example.test", 250)
			before := base64.StdEncoding.EncodeToString([]byte("\x00before\x00synthetic"))
			smtpReply(t, client, "AUTH PLAIN "+before, 235)
			smtpReply(t, client, "XCLIENT ADDR=198.51.100.7 NAME=old-proxy.example", 250)
			smtpReply(t, client, "MAIL FROM:<old@example.test>", 250)
			smtpReply(t, client, "RCPT TO:<old-recipient@example.test>", 250)
			smtpReply(t, client, "STARTTLS", 220)
			secure := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
			if err := secure.Handshake(); err != nil {
				t.Fatalf("verified TLS handshake: %v", err)
			}
			client = textproto.NewConn(secure)
			if requireAuth {
				smtpReply(t, client, "MAIL FROM:<premature@example.test>", 530)
			} else {
				smtpReply(t, client, "MAIL FROM:<premature@example.test>", 503)
			}
			smtpReply(t, client, "EHLO after.example.test", 250)
			if requireAuth {
				smtpReply(t, client, "MAIL FROM:<unauthenticated@example.test>", 530)
				after := base64.StdEncoding.EncodeToString([]byte("\x00after\x00synthetic"))
				smtpReply(t, client, "AUTH PLAIN "+after, 235)
			}
			smtpReply(t, client, "RCPT TO:<stale@example.test>", 503)
			smtpReply(t, client, "MAIL FROM:<new@example.test>", 250)
			smtpReply(t, client, "RCPT TO:<new-recipient@example.test>", 250)
			smtpReply(t, client, "DATA", 354)
			smtpReply(t, client, "Subject: synthetic\r\n\r\nnew body\r\n.", 250)
			smtpReply(t, client, "QUIT", 221)
			got := <-captures
			if got.from != "new@example.test" || !reflect.DeepEqual(got.to, []string{"new-recipient@example.test"}) || strings.Contains(got.data, "old-proxy.example") || strings.Contains(got.data, "198.51.100.7") || strings.Contains(got.data, "before.example.test") || !strings.Contains(got.data, "[127.0.0.1]") {
				t.Fatal("post-TLS capture retained pre-TLS envelope or client identity")
			}
			wantIdentity := ""
			if requireAuth {
				wantIdentity = "after"
			}
			if got.username != wantIdentity {
				t.Fatal("post-TLS capture retained pre-TLS authentication")
			}
		})
	}
}

func TestSTARTTLSFailedHandshakeClosesSession(t *testing.T) {
	// A server without a certificate cannot complete a TLS handshake.
	client, conn, roots := startTLSServer(t, &Server{TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}})
	smtpReply(t, client, "EHLO before.example.test", 250)
	smtpReply(t, client, "STARTTLS", 220)
	secure := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err := secure.Handshake(); err == nil {
		t.Fatal("TLS handshake without a server certificate unexpectedly succeeded")
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var response [512]byte
	n, err := conn.Read(response[:])
	if n != 0 || err == nil {
		t.Fatalf("failed TLS session remained readable: %q", response[:n])
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		t.Fatal("failed TLS session did not close")
	}
}

func TestSTARTTLSScopedCredentialMustBeReauthenticated(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldPolicy := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.ScopedEmailCallbackPolicyFile
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "starttls.db"), "", true, false, ""
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.ScopedEmailCallbackPolicyFile = oldDB, oldTenant, oldLocal, oldOpen, oldPolicy
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "STARTTLS scope")
	if err != nil {
		t.Fatal(err)
	}
	var credentials []struct {
		environment, id, secret string
	}
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		environments, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatal("test environment missing")
		}
		token, secret, err := storage.IssueServiceToken(ctx, environments[0].ID, "SMTP", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		credentials = append(credentials, struct{ environment, id, secret string }{environments[0].ID, token.ID, secret})
	}
	srv := &Server{
		AuthHandler: authHandler, AuthIdentity: scopedSMTPIdentity, AuthRequired: true,
		AuthMechs: map[string]bool{"PLAIN": true}, MsgIDHandler: mailHandler,
	}
	client, conn, roots := startTLSServer(t, srv)
	smtpReply(t, client, "EHLO before.example.test", 250)
	before := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + credentials[0].id + "\x00" + credentials[0].secret))
	smtpReply(t, client, "AUTH PLAIN "+before, 235)
	smtpReply(t, client, "STARTTLS", 220)
	secure := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err := secure.Handshake(); err != nil {
		t.Fatalf("verified TLS handshake: %v", err)
	}
	client = textproto.NewConn(secure)
	smtpReply(t, client, "EHLO after.example.test", 250)
	smtpReply(t, client, "MAIL FROM:<sender@example.test>", 530)
	after := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + credentials[1].id + "\x00" + credentials[1].secret))
	smtpReply(t, client, "AUTH PLAIN "+after, 235)
	send := func(want int) {
		t.Helper()
		smtpReply(t, client, "MAIL FROM:<sender@example.test>", 250)
		smtpReply(t, client, "RCPT TO:<recipient@example.test>", 250)
		smtpReply(t, client, "DATA", 354)
		smtpReply(t, client, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody\r\n.", want)
	}
	send(250)
	if err := storage.RevokeServiceToken(ctx, credentials[1].environment, credentials[1].id); err != nil {
		t.Fatal(err)
	}
	send(451)
	smtpReply(t, client, "QUIT", 221)
	for i, credential := range credentials {
		items, err := storage.ListEnvironmentMessages(credential.environment, 0, 0, 10)
		if err != nil || len(items) != i {
			t.Fatalf("environment %d contains %d captures: %v", i, len(items), err)
		}
		if i == 1 {
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Username != "smtp" || !strings.Contains(message.Text, "Body") {
				t.Fatal("post-TLS scoped capture was not stored correctly")
			}
		}
	}
}
