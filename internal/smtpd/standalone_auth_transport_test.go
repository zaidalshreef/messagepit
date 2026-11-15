package smtpd

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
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
)

// This fixture runs in a separate test process so configuration globals and
// the production listener can be exercised without touching a workspace DB.
func TestSMTPStandaloneAuthFixture(t *testing.T) {
	if os.Getenv("MIM_TEST_SMTP_AUTH_FIXTURE") != "1" {
		t.Skip("subprocess fixture")
	}
	config.SMTPListen = os.Getenv("MIM_TEST_SMTP_LISTEN")
	config.SMTPTLSCert, config.SMTPTLSKey = os.Getenv("MIM_TEST_SMTP_CERT"), os.Getenv("MIM_TEST_SMTP_KEY")
	config.SMTPAuthFile = os.Getenv("MP_SMTP_AUTH_FILE")
	config.SMTPAuthAllowInsecure = os.Getenv("MIM_TEST_SMTP_INSECURE") == "1"
	config.SMTPAuthAcceptAny = os.Getenv("MIM_TEST_SMTP_ACCEPT_ANY") == "1"
	config.SMTPRequireTLS = os.Getenv("MIM_TEST_SMTP_IMPLICIT") == "1"
	config.SMTPRequireSTARTTLS = os.Getenv("MIM_TEST_SMTP_REQUIRED_STARTTLS") == "1"
	config.OpenWorkspace = os.Getenv("MIM_TEST_SMTP_OPEN") == "1"
	if value := os.Getenv("MP_SMTP_AUTH"); value != "" {
		if err := auth.SetSMTPAuth(value); err != nil {
			t.Fatal(err)
		}
	}
	if err := config.VerifyConfig(); err != nil {
		if expected := os.Getenv("MIM_TEST_SMTP_EXPECT_ERROR"); expected != "" && strings.Contains(err.Error(), expected) {
			return
		}
		t.Fatalf("invalid synthetic configuration: %v", err)
	}
	if os.Getenv("MIM_TEST_SMTP_EXPECT_ERROR") != "" {
		t.Fatal("invalid synthetic configuration was accepted")
	}
	if config.SMTPRequireTLS && config.SMTPRequireSTARTTLS {
		t.Fatal("implicit TLS configuration also requires STARTTLS")
	}
	handler := func(_ net.Addr, from string, to []string, data []byte, _ *string) (string, error) {
		if from != "sender@example.test" || len(to) != 1 || to[0] != "recipient@example.test" || !bytes.Contains(data, []byte("Subject: Synthetic")) {
			return "", errors.New("554 5.0.0 Unexpected synthetic envelope")
		}
		return "synthetic", nil
	}
	if err := listenAndServe(config.SMTPListen, handler, authHandler); err != nil {
		t.Fatal(err)
	}
}

type standaloneAuthCase struct {
	name, credentials, transport string
	insecure, open               bool
	expectedError                string
}

func startStandaloneAuthFixture(t *testing.T, tc standaloneAuthCase) (string, *tls.Config) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	env := []string{"MIM_TEST_SMTP_AUTH_FIXTURE=1", "MIM_TEST_SMTP_LISTEN=" + address}
	var clientTLS *tls.Config
	if tc.transport != "none" {
		serverTLS, roots := pipeliningTLSConfigs(t)
		clientTLS = roots
		cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverTLS.Certificates[0].Certificate[0]})
		private, err := x509.MarshalPKCS8PrivateKey(serverTLS.Certificates[0].PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})
		dir := t.TempDir()
		certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
		if err := os.WriteFile(certPath, cert, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, key, 0600); err != nil {
			t.Fatal(err)
		}
		env = append(env, "MIM_TEST_SMTP_CERT="+certPath, "MIM_TEST_SMTP_KEY="+keyPath)
	}
	switch tc.credentials {
	case "environment":
		// The production environment loader passes MP_SMTP_AUTH to this parser.
		env = append(env, "MP_SMTP_AUTH=testuser:testpassword")
	case "file":
		path := filepath.Join(t.TempDir(), "smtp-auth")
		if err := os.WriteFile(path, []byte("testuser:testpassword\n"), 0600); err != nil {
			t.Fatal(err)
		}
		env = append(env, "MP_SMTP_AUTH_FILE="+path)
	case "any":
		env = append(env, "MIM_TEST_SMTP_ACCEPT_ANY=1")
	}
	if tc.insecure {
		env = append(env, "MIM_TEST_SMTP_INSECURE=1")
	}
	if tc.transport == "implicit" {
		env = append(env, "MIM_TEST_SMTP_IMPLICIT=1")
	}
	if tc.transport == "required" {
		env = append(env, "MIM_TEST_SMTP_REQUIRED_STARTTLS=1")
	}
	if tc.open {
		env = append(env, "MIM_TEST_SMTP_OPEN=1")
	}
	if tc.expectedError != "" {
		env = append(env, "MIM_TEST_SMTP_EXPECT_ERROR="+tc.expectedError)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSMTPStandaloneAuthFixture$", "-test.timeout=20s")
	// Only pass the synthetic fixture environment, not a developer's credentials
	// or unrelated configuration from the parent process.
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if tc.expectedError != "" {
		if err := cmd.Run(); err != nil {
			t.Fatalf("configuration validation failed: %v: %s", err, output.String())
		}
		return "", nil
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
	})
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			// Make cleanup nonblocking after observing early process termination.
			done <- err
			t.Fatalf("SMTP fixture exited: %v: %s", err, output.String())
		default:
		}
		conn, err := net.DialTimeout("tcp4", address, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return address, clientTLS
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("SMTP fixture did not start")
	return "", nil
}

func standaloneAuthConnection(t *testing.T, address string, tlsConfig *tls.Config) (*sizeSMTPClient, net.Conn) {
	t.Helper()
	var conn net.Conn
	var err error
	if tlsConfig == nil {
		conn, err = net.DialTimeout("tcp4", address, 3*time.Second)
	} else {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp4", address, tlsConfig)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := &sizeSMTPClient{t: t, conn: textproto.NewConn(conn)}
	if _, _, err := client.conn.ReadResponse(220); err != nil {
		t.Fatal(err)
	}
	return client, conn
}

func standaloneAuthCapture(t *testing.T, client *sizeSMTPClient) {
	t.Helper()
	client.command("MAIL FROM:<sender@example.test>", 250)
	client.command("RCPT TO:<recipient@example.test>", 250)
	client.command("DATA", 354)
	writer := client.conn.DotWriter()
	if _, err := io.WriteString(writer, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nbody\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.conn.ReadResponse(250); err != nil {
		t.Fatalf("synthetic capture failed: %v", err)
	}
}

func TestStandaloneSMTPAuthTransport(t *testing.T) {
	for _, tc := range []standaloneAuthCase{
		{name: "environment optional STARTTLS", credentials: "environment", transport: "starttls"},
		{name: "file optional STARTTLS", credentials: "file", transport: "starttls"},
		{name: "accept-any optional STARTTLS", credentials: "any", transport: "starttls"},
		{name: "environment required STARTTLS", credentials: "environment", transport: "required"},
		{name: "file required STARTTLS", credentials: "file", transport: "required"},
		{name: "accept-any required STARTTLS", credentials: "any", transport: "required"},
		{name: "environment insecure opt-in", credentials: "environment", transport: "none", insecure: true},
		{name: "file insecure opt-in", credentials: "file", transport: "none", insecure: true},
		{name: "accept-any insecure opt-in", credentials: "any", transport: "none", insecure: true},
		{name: "environment optional STARTTLS with insecure opt-in", credentials: "environment", transport: "starttls", insecure: true},
		{name: "file optional STARTTLS with insecure opt-in", credentials: "file", transport: "starttls", insecure: true},
		{name: "accept-any optional STARTTLS with insecure opt-in", credentials: "any", transport: "starttls", insecure: true},
		{name: "environment implicit TLS", credentials: "environment", transport: "implicit"},
		{name: "file implicit TLS", credentials: "file", transport: "implicit"},
		{name: "accept-any implicit TLS", credentials: "any", transport: "implicit"},
		{name: "standalone no authentication", transport: "none"},
		{name: "open workspace no authentication", transport: "none", open: true},
		{name: "open workspace optional STARTTLS", transport: "starttls", open: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			address, trustedTLS := startStandaloneAuthFixture(t, tc)
			if tc.transport == "implicit" {
				plain, err := net.DialTimeout("tcp4", address, 3*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				if err := plain.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(plain, "EHLO plaintext.example.test\r\n"); err != nil {
					t.Fatal(err)
				}
				var reply [16]byte
				n, readErr := plain.Read(reply[:])
				_ = plain.Close()
				var networkErr net.Error
				if n > 0 && reply[0] != 0x15 {
					t.Fatal("implicit TLS listener returned a plaintext SMTP reply")
				}
				if n == 0 && (readErr == nil || errors.As(readErr, &networkErr) && networkErr.Timeout()) {
					t.Fatal("implicit TLS listener did not reject plaintext")
				}
			}
			mechanisms := []string{"PLAIN", "LOGIN"}
			if tc.credentials == "" {
				mechanisms = []string{""}
			}
			for _, mechanism := range mechanisms {
				t.Run(mechanism, func(t *testing.T) {
					var initialTLS *tls.Config
					if tc.transport == "implicit" {
						initialTLS = trustedTLS
					}
					client, raw := standaloneAuthConnection(t, address, initialTLS)
					extensions := smtpReply(t, client.conn, "EHLO local.example.test", 250)
					if tc.transport == "starttls" || tc.transport == "required" {
						wantReset := 250
						if tc.transport == "required" {
							wantReset = 530
						}
						client.command("RSET", wantReset)
						if tc.insecure {
							if !strings.Contains(strings.ToUpper(extensions), "AUTH ") {
								t.Fatal("plaintext AUTH was not advertised with explicit insecure opt-in")
							}
							if tc.credentials != "any" {
								authExchange(t, client, mechanism, "testuser", "wrong-password", 535)
								authExchange(t, client, mechanism, "testuser", "testpassword", 235)
							} else {
								authExchange(t, client, mechanism, "arbitrary-user", "arbitrary-password", 235)
							}
							standaloneAuthCapture(t, client)
						} else {
							if strings.Contains(strings.ToUpper(extensions), "AUTH ") {
								t.Fatal("plaintext AUTH was advertised without an explicit insecure opt-in")
							}
							want := 504
							if tc.transport == "required" {
								want = 530
							}
							if mechanism == "PLAIN" {
								encoded := base64.StdEncoding.EncodeToString([]byte("\x00testuser\x00testpassword"))
								client.command("AUTH PLAIN "+encoded, want)
							} else if mechanism == "LOGIN" {
								client.command("AUTH LOGIN", want)
							}
							if tc.transport == "starttls" && (tc.credentials == "any" || tc.credentials == "") {
								standaloneAuthCapture(t, client)
							} else {
								client.command("MAIL FROM:<sender@example.test>", 530)
							}
						}
						client.command("STARTTLS", 220)
						secure := tls.Client(raw, trustedTLS)
						if err := secure.Handshake(); err != nil {
							t.Fatal(err)
						}
						client.conn = textproto.NewConn(secure)
						extensions = smtpReply(t, client.conn, "EHLO secure.example.test", 250)
					}
					if mechanism != "" {
						if upper := strings.ToUpper(extensions); !strings.Contains(upper, "AUTH ") || !strings.Contains(upper, mechanism) {
							t.Fatal("available authentication mechanism was not advertised")
						}
						if tc.credentials != "any" {
							authExchange(t, client, mechanism, "testuser", "wrong-password", 535)
							authExchange(t, client, mechanism, "testuser", "testpassword", 235)
						} else {
							authExchange(t, client, mechanism, "arbitrary-user", "arbitrary-password", 235)
						}
					}
					standaloneAuthCapture(t, client)
					client.command("QUIT", 221)
				})
			}
		})
	}
}

func TestStandaloneSMTPAuthConfigurationRejections(t *testing.T) {
	for _, tc := range []standaloneAuthCase{
		{name: "environment requires TLS or explicit opt-in", credentials: "environment", transport: "none", expectedError: "authentication requires STARTTLS or TLS encryption"},
		{name: "file requires TLS or explicit opt-in", credentials: "file", transport: "none", expectedError: "authentication requires STARTTLS or TLS encryption"},
		{name: "accept-any requires TLS or explicit opt-in", credentials: "any", transport: "none", expectedError: "authentication requires STARTTLS or TLS encryption"},
		{name: "implicit TLS and insecure override conflict", credentials: "environment", transport: "implicit", insecure: true, expectedError: "TLS cannot be required with --smtp-auth-allow-insecure"},
		{name: "required STARTTLS and insecure override conflict", credentials: "environment", transport: "required", insecure: true, expectedError: "TLS cannot be required with --smtp-auth-allow-insecure"},
	} {
		t.Run(tc.name, func(t *testing.T) { startStandaloneAuthFixture(t, tc) })
	}
}
