package smtpd

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func pipelineCommands(t *testing.T, client *textproto.Conn, commands string, codes ...int) {
	t.Helper()
	if _, err := client.W.WriteString(commands); err != nil {
		t.Fatal(err)
	}
	if err := client.W.Flush(); err != nil {
		t.Fatal(err)
	}
	for _, want := range codes {
		code, _, err := client.ReadResponse(want)
		if err != nil || code != want {
			t.Fatalf("pipelined reply = %d, want %d: %v", code, want, err)
		}
	}
}

func TestSMTPPipeliningOrderedTransactionsAndRecovery(t *testing.T) {
	observed := make(chan observedEnvelope, 4)
	calls := 0
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 512,
		HandlerRcpt: func(_ net.Addr, _, recipient string) bool { return recipient != "rejected@example.test" },
		Handler: func(_ net.Addr, from string, to []string, data []byte) error {
			observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
			calls++
			if calls == 1 {
				return errors.New("451 4.3.0 Synthetic temporary failure")
			}
			return nil
		}}
	client := newSizeSMTPClient(t, server)
	if err := client.conn.PrintfLine("EHLO pipeline.example.test"); err != nil {
		t.Fatal(err)
	}
	_, extensions, err := client.conn.ReadResponse(250)
	if err != nil || !strings.Contains("\n"+extensions+"\n", "\nPIPELINING\n") {
		t.Fatal("SMTP server did not advertise PIPELINING")
	}
	// No DATA body follows a rejected envelope. A fresh pipelined transaction works.
	pipelineCommands(t, client.conn,
		"MAIL XFROM:<invalid@example.test>\r\nRCPT TO:<rejected@example.test>\r\nDATA\r\n",
		501, 503, 503)
	pipelineCommands(t, client.conn,
		"RSET\r\nMAIL FROM:<first@example.test>\r\nRCPT TO:<rejected@example.test>\r\nRCPT TO:<accepted@example.test>\r\nDATA\r\n",
		250, 250, 550, 250, 354)
	// RFC 2920 permits the end of DATA followed by the next command group.
	pipelineCommands(t, client.conn,
		"Subject: first\r\n\r\nSynthetic first\r\n.\r\nMAIL FROM:<second@example.test>\r\nRCPT TO:<second-recipient@example.test>\r\nDATA\r\n",
		451, 250, 250, 354)
	pipelineCommands(t, client.conn, "Subject: second\r\n\r\nSynthetic second\r\n.\r\nQUIT\r\n", 250, 221)
	first, second := <-observed, <-observed
	if first.from != "first@example.test" || !reflect.DeepEqual(first.to, []string{"accepted@example.test"}) || strings.Contains(first.data, "rejected@example.test") ||
		second.from != "second@example.test" || !reflect.DeepEqual(second.to, []string{"second-recipient@example.test"}) || strings.Contains(second.data, "Synthetic first") {
		t.Fatal("pipelined transactions mixed rejected or previous envelope data")
	}
}

func TestSMTPPipeliningCountsSilentlyDroppedRecipients(t *testing.T) {
	observed := make(chan observedEnvelope, 1)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxRecipients: 2, IgnoreRejectedRecipients: true,
		HandlerRcpt: func(_ net.Addr, _, recipient string) bool { return recipient == "valid@example.test" },
		Handler: func(_ net.Addr, from string, to []string, data []byte) error {
			observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
			return nil
		}}
	client := newSizeSMTPClient(t, server)
	pipelineCommands(t, client.conn, "MAIL FROM:<before-reset@example.test>\r\nRCPT TO:<drop1@example.test>\r\nRSET\r\nRCPT TO:<valid@example.test>\r\n", 250, 250, 250, 503)
	pipelineCommands(t, client.conn, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<drop1@example.test>\r\nRCPT TO:<drop2@example.test>\r\nMAIL FROM:<replacement@example.test>\r\nRCPT TO:<drop3@example.test>\r\nDATA\r\n", 250, 250, 250, 503, 452, 354)
	pipelineCommands(t, client.conn, "Subject: dropped\r\n\r\nSynthetic\r\n.\r\nMAIL FROM:<next@example.test>\r\nRCPT TO:<valid@example.test>\r\nDATA\r\n", 250, 250, 250, 354)
	pipelineCommands(t, client.conn, "Subject: kept\r\n\r\nSynthetic\r\n.\r\nQUIT\r\n", 250, 221)
	select {
	case got := <-observed:
		if got.from != "next@example.test" || !reflect.DeepEqual(got.to, []string{"valid@example.test"}) || strings.Contains(got.data, "Subject: dropped") {
			t.Fatal("dropped recipients entered a capture")
		}
	default:
		t.Fatal("valid follow-up message was not captured")
	}
}

// prefixTLSConn places STARTTLS and the ClientHello in one write, then consumes
// the plaintext 220 reply without discarding any following encrypted bytes.
type prefixTLSConn struct {
	net.Conn
	reader                *bufio.Reader
	firstWrite, firstRead bool
}

func (c *prefixTLSConn) Write(p []byte) (int, error) {
	if c.firstWrite {
		return c.Conn.Write(p)
	}
	c.firstWrite = true
	prefix := []byte("STARTTLS\r\n")
	combined := append(append([]byte(nil), prefix...), p...)
	n, err := c.Conn.Write(combined)
	if n < len(prefix) {
		return 0, io.ErrShortWrite
	}
	return n - len(prefix), err
}

func (c *prefixTLSConn) Read(p []byte) (int, error) {
	if !c.firstRead {
		c.firstRead = true
		if _, _, err := textproto.NewReader(c.reader).ReadResponse(220); err != nil {
			return 0, err
		}
	}
	return c.reader.Read(p)
}

func pipeliningTLSConfigs(t *testing.T) (*tls.Config, *tls.Config) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12},
		&tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12}
}

func TestSTARTTLSRetainsBufferedHandshakeBytes(t *testing.T) {
	serverTLS, clientTLS := pipeliningTLSConfigs(t)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, TLSConfig: serverTLS}
	client := newRecoveryClient(t, server, nil)
	if _, err := fmt.Fprint(client.conn, "EHLO pipeline.example.test\r\n"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := textproto.NewReader(client.reader).ReadResponse(250); err != nil {
		t.Fatal(err)
	}
	if err := client.conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	secure := tls.Client(&prefixTLSConn{Conn: client.conn, reader: client.reader}, clientTLS)
	if err := secure.Handshake(); err != nil {
		t.Fatalf("verified TLS handshake lost buffered bytes: %v", err)
	}
	smtp := textproto.NewConn(secure)
	if err := smtp.PrintfLine("EHLO after.example.test"); err != nil {
		t.Fatal(err)
	}
	if _, extensions, err := smtp.ReadResponse(250); err != nil || !strings.Contains("\n"+extensions+"\n", "\nPIPELINING\n") {
		t.Fatal("post-TLS EHLO did not advertise pipelining")
	}
	pipelineCommands(t, smtp, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<receiver@example.test>\r\nDATA\r\n", 250, 250, 354)
	pipelineCommands(t, smtp, "Subject: synthetic\r\n\r\nbody\r\n.\r\nQUIT\r\n", 250, 221)
}

func TestSTARTTLSRejectsBufferedPlaintext(t *testing.T) {
	serverTLS, _ := pipeliningTLSConfigs(t)
	client := newRecoveryClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, TLSConfig: serverTLS}, nil)
	if _, err := fmt.Fprint(client.conn, "EHLO pipeline.example.test\r\n"); err != nil {
		t.Fatal(err)
	}
	reader := textproto.NewReader(client.reader)
	if _, _, err := reader.ReadResponse(250); err != nil {
		t.Fatal(err)
	}
	// The server's line reader receives the command and following plaintext in
	// one net.Pipe read. The plaintext is not valid TLS and must not disappear.
	if _, err := fmt.Fprint(client.conn, "STARTTLS\r\nNOOP\r\n"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reader.ReadResponse(220); err != nil {
		t.Fatal(err)
	}
	if err := client.conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var reply [128]byte
	n, err := client.reader.Read(reply[:])
	if n != 0 && reply[0] != 0x15 { // A TLS alert is allowed; SMTP is not.
		t.Fatal("buffered plaintext received an SMTP response")
	}
	if n > 0 {
		_, err = client.reader.Read(reply[:])
	}
	var networkErr net.Error
	if err == nil || errors.As(err, &networkErr) && networkErr.Timeout() {
		t.Fatal("invalid buffered TLS input did not close the connection")
	}
}

func TestSMTPPipeliningCaptureModesAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldEnvironment, oldPolicy := config.OpenCaptureEnvironment, config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() {
				config.OpenCaptureEnvironment, config.ScopedEmailCallbackPolicyFile = oldEnvironment, oldPolicy
			})
			config.ScopedEmailCallbackPolicyFile = ""
			if mode == "open" {
				config.OpenCaptureEnvironment = fixture.environment
			}
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler}
			var writer storage.ServiceToken
			var secret string
			if mode == "local" {
				var err error
				writer, secret, err = storage.IssueServiceToken(context.Background(), fixture.environment, "Pipelined writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			client := newSizeSMTPClient(t, server)
			if mode == "local" {
				viewer, viewerSecret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "Pipelined viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				encoded := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + viewer.ID + "\x00" + viewerSecret))
				client.command("AUTH PLAIN "+encoded, 535)
				pipelineCommands(t, client.conn, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<receiver@example.test>\r\nDATA\r\n", 530, 530, 530)
				encoded = base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + writer.ID + "\x00" + secret))
				client.command("AUTH PLAIN "+encoded, 235)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_pipeline BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-storage-failure'); END`); err != nil {
				t.Fatal(err)
			}
			pipelineCommands(t, client.conn, "MAIL FROM:<failed@example.test>\r\nRCPT TO:<receiver@example.test>\r\nDATA\r\n", 250, 250, 354)
			pipelineCommands(t, client.conn, "From: failed@example.test\r\nTo: receiver@example.test\r\nSubject: Failure\r\n\r\nSynthetic\r\n.\r\n", 451)
			if len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("failed capture was stored")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_pipeline`); err != nil {
				t.Fatal(err)
			}
			pipelineCommands(t, client.conn, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<receiver@example.test>\r\nDATA\r\n", 250, 250, 354)
			pipelineCommands(t, client.conn, "From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Recovery\r\n\r\nSynthetic\r\n.\r\n", 250)
			if mode == "local" {
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, writer.ID); err != nil {
					t.Fatal(err)
				}
				pipelineCommands(t, client.conn, "MAIL FROM:<revoked@example.test>\r\nRCPT TO:<receiver@example.test>\r\nDATA\r\n", 250, 250, 354)
				pipelineCommands(t, client.conn, "From: revoked@example.test\r\nTo: receiver@example.test\r\nSubject: Revoked\r\n\r\nSynthetic\r\n.\r\n", 451)
			}
			client.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 || items[0].Subject != "Recovery" {
				t.Fatal("pipelined capture did not recover")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("pipelined capture crossed environments")
			}
		})
	}
}

func TestSMTPPythonClientPipelinesCommands(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python SMTP client unavailable")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	observed := make(chan observedEnvelope, 1)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
		observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
		return nil
	}}
	done := make(chan struct{})
	go func() { _ = server.Serve(listener); close(done) }()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	script := `import smtplib, sys
with smtplib.SMTP('127.0.0.1', int(sys.argv[1]), timeout=5) as client:
    assert client.ehlo()[0] == 250 and client.has_extn('pipelining')
    client.putcmd('MAIL', 'FROM:<sender@example.test>')
    client.putcmd('RCPT', 'TO:<receiver@example.test>')
    client.putcmd('DATA')
    assert [client.getreply()[0] for _ in range(3)] == [250, 250, 354]
    client.send(b'Subject: Python pipelining\r\n\r\nSynthetic\r\n.\r\nNOOP\r\n')
    assert [client.getreply()[0] for _ in range(2)] == [250, 250]
`
	cmd := exec.Command(python, "-c", script, fmt.Sprint(listener.Addr().(*net.TCPAddr).Port))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("local Python SMTP client failed: %v: %s", err, out)
	}
	select {
	case got := <-observed:
		if got.from != "sender@example.test" || !reflect.DeepEqual(got.to, []string{"receiver@example.test"}) || !strings.Contains(got.data, "Python pipelining") {
			t.Fatal("Python SMTP capture changed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Python SMTP capture missing")
	}
}

func TestSMTPPipeliningTLSModes(t *testing.T) {
	for _, mode := range []string{"starttls", "implicit"} {
		t.Run(mode, func(t *testing.T) {
			observed := make(chan observedEnvelope, 1)
			server := &Server{Handler: func(_ net.Addr, from string, to []string, data []byte) error {
				observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
				return nil
			}}
			var client *textproto.Conn
			if mode == "starttls" {
				plain, conn, roots := startTLSServer(t, server)
				smtpReply(t, plain, "EHLO before.example.test", 250)
				smtpReply(t, plain, "STARTTLS", 220)
				secure := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS12})
				if err := secure.Handshake(); err != nil {
					t.Fatalf("verified STARTTLS handshake: %v", err)
				}
				client = textproto.NewConn(secure)
			} else {
				serverTLS, clientTLS := pipeliningTLSConfigs(t)
				server.Hostname, server.DisableReverseDNS, server.TLSConfig = "localhost", true, serverTLS
				listener, err := tls.Listen("tcp4", "127.0.0.1:0", serverTLS)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() { _ = server.Serve(listener); close(done) }()
				t.Cleanup(func() { _ = listener.Close(); <-done })
				secure, err := tls.Dial("tcp4", listener.Addr().String(), clientTLS)
				if err != nil {
					t.Fatalf("verified implicit TLS handshake: %v", err)
				}
				if err := secure.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = secure.Close() })
				client = textproto.NewConn(secure)
				if _, _, err := client.ReadResponse(220); err != nil {
					t.Fatal(err)
				}
			}
			if err := client.PrintfLine("EHLO secure.example.test"); err != nil {
				t.Fatal(err)
			}
			_, extensions, err := client.ReadResponse(250)
			if err != nil || !strings.Contains("\n"+extensions+"\n", "\nPIPELINING\n") {
				t.Fatal("secure EHLO omitted pipelining")
			}
			pipelineCommands(t, client, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<receiver@example.test>\r\nDATA\r\n", 250, 250, 354)
			pipelineCommands(t, client, "Subject: Secure pipeline\r\n\r\nSynthetic\r\n.\r\nQUIT\r\n", 250, 221)
			select {
			case got := <-observed:
				if got.from != "sender@example.test" || !reflect.DeepEqual(got.to, []string{"receiver@example.test"}) {
					t.Fatal("secure pipeline changed envelope")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("secure pipeline did not capture")
			}
		})
	}
}
