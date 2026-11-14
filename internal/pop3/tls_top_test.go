package pop3

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/storage"
)

const pop3TLSHeaders = "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: POP3 TLS fixture\r\n"
const pop3TLSBody = "first body line\r\nsecond body line\r\n.\r\n.leading body line\r\nlast body line\r\n"
const pop3LFMessage = "From: sender@example.test\nTo: recipient@example.test\nSubject: POP3 LF fixture\n\nfirst body line\nsecond body line\n.\n.leading body line\nlast body line\n"
const pop3EdgeMessage = ".X-Synthetic: preserved\r\nFrom: sender@example.test\r\nTo: recipient@example.test\r\nSubject: POP3 edge fixture\r\n\r\n\r\nsecond body line\r\n.third body line"
const pop3TrailingMessage = "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: POP3 trailing fixture\r\n\r\nbody\r\n\r\n"

func expectedPOP3Message(raw string) string {
	decoded := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasSuffix(decoded, "\n") {
		decoded += "\n"
	}
	return decoded
}

// The subprocess uses the actual configured listener and disposable SQLite data.
func TestPOP3TLSFixtureProcess(t *testing.T) {
	if os.Getenv("MIM_TEST_POP3_TLS_WORKER") != "1" {
		return
	}
	mode := os.Getenv("MIM_TEST_POP3_TLS_MODE")
	config.POP3Listen = os.Getenv("MIM_TEST_POP3_TLS_ADDR")
	config.POP3TLSCert = os.Getenv("MIM_TEST_POP3_TLS_CERT")
	config.POP3TLSKey = os.Getenv("MIM_TEST_POP3_TLS_KEY")
	config.Database = os.Getenv("MIM_TEST_POP3_TLS_DB")
	if tenant := os.Getenv("MIM_TEST_POP3_TLS_TENANT"); tenant != "" {
		config.TenantID = config.DBTenantID(tenant)
	}
	config.OpenWorkspace, config.LocalAuth = mode == "open", mode == "local"
	config.LocalPublicURL, config.LocalAdminPassword = "http://127.0.0.1:8025", ""
	if err := auth.SetPOP3Auth("synthetic-user:synthetic-password"); err != nil {
		t.Fatal(err)
	}
	if err := config.VerifyConfig(); err != nil {
		if mode != "standalone" && strings.Contains(err.Error(), "POP3 password authentication") {
			fmt.Println("EXPECTED_SHARED_POP3_REJECTION")
			return
		}
		t.Fatalf("configuration failed: %v", err)
	}
	if mode != "standalone" {
		t.Fatal("shared configuration accepted unscoped POP3 credentials")
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	for _, raw := range []string{
		pop3TLSHeaders + "\r\n" + pop3TLSBody,
		pop3LFMessage,
		pop3EdgeMessage,
		pop3TrailingMessage,
	} {
		body := []byte(raw)
		id, err := storage.Store(&body, nil)
		if err != nil || id == "" {
			t.Fatal("synthetic POP3 message was not stored")
		}
	}
	Run()
}

func pop3TLSCertificate(t *testing.T) (string, string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	certPath, keyPath := filepath.Join(t.TempDir(), "pop3.pem"), filepath.Join(t.TempDir(), "pop3-key.pem")
	if err := os.WriteFile(certPath, certificate, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate) {
		t.Fatal("synthetic root was invalid")
	}
	return certPath, keyPath, roots
}

func pop3TLSWorker(t *testing.T, mode, certPath, keyPath string) (string, *exec.Cmd) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestPOP3TLSFixtureProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "MIM_TEST_POP3_TLS_WORKER=1", "MIM_TEST_POP3_TLS_MODE="+mode, "MIM_TEST_POP3_TLS_ADDR="+addr,
		"MIM_TEST_POP3_TLS_CERT="+certPath, "MIM_TEST_POP3_TLS_KEY="+keyPath, "MIM_TEST_POP3_TLS_DB="+filepath.Join(t.TempDir(), "pop3.db"))
	return addr, cmd
}

type pop3TLSClient struct {
	conn net.Conn
	read *textproto.Reader
}

func (c *pop3TLSClient) command(t *testing.T, command, want string) {
	t.Helper()
	if _, err := fmt.Fprintf(c.conn, "%s\r\n", command); err != nil {
		t.Fatal("POP3 command write failed")
	}
	line, err := c.read.ReadLine()
	if err != nil || !strings.HasPrefix(line, want) {
		t.Fatalf("POP3 %s returned unexpected status", strings.Fields(command)[0])
	}
}

func (c *pop3TLSClient) multiline(t *testing.T, command string) string {
	t.Helper()
	c.command(t, command, "+OK")
	data, err := io.ReadAll(c.read.DotReader())
	if err != nil {
		t.Fatal("POP3 multiline response failed")
	}
	return string(data)
}

func connectPOP3TLS(t *testing.T, addr string, roots *x509.CertPool) *pop3TLSClient {
	t.Helper()
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr,
		&tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal("trusted POP3 TLS connection failed")
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
	greeting, err := c.read.ReadLine()
	if err != nil || !strings.HasPrefix(greeting, "+OK") {
		t.Fatal("POP3 greeting failed")
	}
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "+OK")
	return c
}

func startPOP3Worker(t *testing.T, addr string, cmd *exec.Cmd) {
	t.Helper()
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var workerErr error
	go func() { workerErr = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp4", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		select {
		case <-done:
			t.Fatalf("POP3 fixture exited: %v, %s", workerErr, output.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("POP3 TLS listener did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPOP3TLSClientAndTOP(t *testing.T) {
	certPath, keyPath, roots := pop3TLSCertificate(t)
	addr, cmd := pop3TLSWorker(t, "standalone", certPath, keyPath)
	startPOP3Worker(t, addr, cmd)
	_, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr,
		&tls.Config{RootCAs: x509.NewCertPool(), ServerName: "localhost", MinVersion: tls.VersionTLS12})
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatal("untrusted POP3 certificate was not rejected")
	}
	connect := func(t *testing.T) *pop3TLSClient {
		return connectPOP3TLS(t, addr, roots)
	}
	t.Run("bad-password-and-retry", func(t *testing.T) {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", addr,
			&tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
		if err != nil {
			t.Fatal("trusted POP3 TLS connection failed")
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		client := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
		greeting, err := client.read.ReadLine()
		if err != nil || !strings.HasPrefix(greeting, "+OK") {
			t.Fatal("POP3 greeting failed")
		}
		client.command(t, "USER synthetic-user", "+OK")
		client.command(t, "PASS wrong-password", "-ERR")
		client.command(t, "STAT", "-ERR")
		client.command(t, "USER synthetic-user", "+OK")
		client.command(t, "PASS synthetic-password", "+OK")
		client.command(t, "NOOP", "+OK")
		client.command(t, "QUIT", "+OK")
	})
	c := connect(t)
	c.command(t, "STAT", "+OK 4 ")
	ids := map[string]int{}
	for i := 1; i <= 4; i++ {
		message := c.multiline(t, fmt.Sprintf("RETR %d", i))
		var original string
		if strings.Contains(message, "Subject: POP3 TLS fixture") {
			ids["crlf"] = i
			original = pop3TLSHeaders + "\r\n" + pop3TLSBody
		} else if strings.Contains(message, "Subject: POP3 LF fixture") {
			ids["lf"] = i
			original = pop3LFMessage
		} else if strings.Contains(message, "Subject: POP3 edge fixture") {
			ids["edge"] = i
			original = pop3EdgeMessage
		} else if strings.Contains(message, "Subject: POP3 trailing fixture") {
			ids["trailing"] = i
			original = pop3TrailingMessage
		}
		if message != expectedPOP3Message(original) {
			t.Error("RETR did not preserve the first dot or exact line termination")
		}
		if original != pop3EdgeMessage && original != pop3TrailingMessage && !strings.Contains(message, "first body line\nsecond body line\n.\n.leading body line\nlast body line") {
			t.Fatal("TLS POP3 retrieval lost synthetic content")
		}
	}
	if len(ids) != 4 {
		t.Fatal("synthetic POP3 messages were not retrieved")
	}
	c.command(t, "NOOP", "+OK")
	c.command(t, "QUIT", "+OK")
	for mode, id := range ids {
		if mode == "edge" || mode == "trailing" {
			continue
		}
		for _, tc := range []struct {
			name  string
			count int
			body  string
		}{
			{"headers-only", 0, ""},
			{"one-line", 1, "first body line\n"},
			{"two-lines", 2, "first body line\nsecond body line\n"},
			{"dot-lines", 4, "first body line\nsecond body line\n.\n.leading body line\n"},
			{"all-lines", 100, "first body line\nsecond body line\n.\n.leading body line\nlast body line\n"},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				c := connect(t)
				got := c.multiline(t, fmt.Sprintf("TOP %d %d", id, tc.count))
				header, body, ok := strings.Cut(got, "\n\n")
				if !ok || !strings.Contains(header, "Subject: POP3 ") || body != tc.body {
					t.Fatal("TOP returned the wrong body lines")
				}
				c.command(t, "NOOP", "+OK")
				c.command(t, "QUIT", "+OK")
			})
		}
	}
	t.Run("leading-dots-and-empty-lines", func(t *testing.T) {
		c := connect(t)
		id := ids["edge"]
		for _, tc := range []struct {
			count int
			body  string
		}{
			{0, ""}, {1, "\n"}, {2, "\nsecond body line\n"}, {100, "\nsecond body line\n.third body line\n"},
		} {
			got := c.multiline(t, fmt.Sprintf("TOP %d %d", id, tc.count))
			header, body, ok := strings.Cut(got, "\n\n")
			if !ok || !strings.HasPrefix(header, ".X-Synthetic: preserved\n") || body != tc.body {
				t.Fatal("TOP mishandled a leading dot, empty line or unterminated body")
			}
			c.command(t, "NOOP", "+OK")
		}
		c.command(t, "QUIT", "+OK")
	})
	t.Run("trailing-blank-line", func(t *testing.T) {
		c := connect(t)
		got := c.multiline(t, fmt.Sprintf("TOP %d 100", ids["trailing"]))
		_, body, ok := strings.Cut(got, "\n\n")
		if !ok || body != "body\n\n" {
			t.Fatal("TOP did not preserve the trailing blank body line")
		}
		c.command(t, "QUIT", "+OK")
	})
	t.Run("invalid-and-deleted", func(t *testing.T) {
		c := connect(t)
		id := ids["crlf"]
		c.command(t, fmt.Sprintf("TOP %d -1", id), "-ERR")
		c.command(t, fmt.Sprintf("TOP %d 1 extra", id), "-ERR")
		c.command(t, fmt.Sprintf("DELE %d", id), "+OK")
		c.command(t, fmt.Sprintf("TOP %d 1", id), "-ERR")
		c.command(t, "RSET", "+OK")
		_ = c.multiline(t, fmt.Sprintf("TOP %d 1", id))
		c.command(t, "NOOP", "+OK")
		c.command(t, "QUIT", "+OK")
	})
}

func TestPOP3TLSSharedConfigurationRejected(t *testing.T) {
	certPath, keyPath, _ := pop3TLSCertificate(t)
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			addr, cmd := pop3TLSWorker(t, mode, certPath, keyPath)
			out, err := cmd.CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("EXPECTED_SHARED_POP3_REJECTION")) {
				t.Fatalf("shared POP3 configuration was not rejected: %v", err)
			}
			conn, err := net.DialTimeout("tcp4", addr, 100*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				t.Fatal("shared POP3 listener was unexpectedly available")
			}
		})
	}
}

func TestPOP3PlaintextTOP(t *testing.T) {
	addr, cmd := pop3TLSWorker(t, "standalone", "", "")
	startPOP3Worker(t, addr, cmd)
	conn, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		t.Fatal("plaintext POP3 connection failed")
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c := &pop3TLSClient{conn: conn, read: textproto.NewReader(bufio.NewReader(conn))}
	greeting, err := c.read.ReadLine()
	if err != nil || !strings.HasPrefix(greeting, "+OK") {
		t.Fatal("POP3 greeting failed")
	}
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "+OK")
	messageID := 0
	for i := 1; i <= 4; i++ {
		if strings.Contains(c.multiline(t, fmt.Sprintf("TOP %d 0", i)), "Subject: POP3 TLS fixture") {
			messageID = i
		}
	}
	if messageID == 0 {
		t.Fatal("plaintext fixture message missing")
	}
	got := c.multiline(t, fmt.Sprintf("TOP %d 1", messageID))
	_, body, ok := strings.Cut(got, "\n\n")
	if !ok || body != "first body line\n" {
		t.Fatal("plaintext TOP returned the wrong body lines")
	}
	for i := 1; i <= 4; i++ {
		message := c.multiline(t, fmt.Sprintf("RETR %d", i))
		original := ""
		switch {
		case strings.Contains(message, "Subject: POP3 TLS fixture"):
			original = pop3TLSHeaders + "\r\n" + pop3TLSBody
		case strings.Contains(message, "Subject: POP3 LF fixture"):
			original = pop3LFMessage
		case strings.Contains(message, "Subject: POP3 edge fixture"):
			original = pop3EdgeMessage
		case strings.Contains(message, "Subject: POP3 trailing fixture"):
			original = pop3TrailingMessage
		}
		if original == "" || message != expectedPOP3Message(original) {
			t.Error("plaintext RETR did not preserve the original message")
		}
	}
	c.command(t, "NOOP", "+OK")
	c.command(t, "QUIT", "+OK")
}
