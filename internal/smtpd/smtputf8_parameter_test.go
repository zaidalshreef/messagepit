package smtpd

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPUTF8ParameterValidationAndRecovery(t *testing.T) {
	observed := make(chan observedEnvelope, 1)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MaxSize: 1024,
		Handler: func(_ net.Addr, from string, to []string, data []byte) error {
			observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
			return nil
		}}
	client := newSizeSMTPClient(t, server)
	client.command("MAIL FROM:<> SMTPUTF8", 250)
	client.command("RCPT TO:<مستلم@مثال.test>", 250)
	client.command("RSET", 250)
	for _, parameters := range []string{"SMTPUTF8=private-marker", "SMTPUTF8=", "SMTPUTF8 SMTPUTF8", "sMtPuTf8,BODY=8BITMIME,SMTPUTF8"} {
		client.command("MAIL FROM:<before@example.test>", 250)
		if err := client.conn.PrintfLine("MAIL FROM:<bad@example.test> %s", parameters); err != nil {
			t.Fatal(err)
		}
		_, message, err := client.conn.ReadResponse(501)
		if err != nil || strings.Contains(message, "private-marker") {
			t.Fatalf("malformed SMTPUTF8 not rejected safely: %v", err)
		}
		client.command("RCPT TO:<not-captured@example.test>", 503)
		client.command("DATA", 503)
		client.command("MAIL FROM:<accepted@example.test> sMtPuTf8 BODY=8BITMIME SIZE=100", 250)
		client.command("RCPT TO:<recipient@example.test>", 250)
		client.command("RSET", 250)
	}
	client.command("MAIL FROM:<accepted@example.test> BODY=8BITMIME,SMTPUTF8,SIZE=100", 250)
	client.command("RCPT TO:<recipient@example.test>", 250)
	// Once a recipient is accepted a replacement MAIL cannot change the transaction.
	client.command("MAIL FROM:<replacement@example.test> SMTPUTF8=bad", 503)
	client.command("DATA", 354)
	writer := client.conn.DotWriter()
	if _, err := writer.Write([]byte("From: accepted@example.test\r\nTo: recipient@example.test\r\nSubject: accepted\r\n\r\nbody\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.conn.ReadResponse(250); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-observed:
		if got.from != "accepted@example.test" || !reflect.DeepEqual(got.to, []string{"recipient@example.test"}) {
			t.Fatal("rejected replacement changed the active envelope")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("accepted message was not captured")
	}
	client.command("QUIT", 221)
}

func TestSMTPUTF8InternationalCaptureAndRecovery(t *testing.T) {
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
			var token storage.ServiceToken
			var secret string
			if mode == "local" {
				var err error
				token, secret, err = storage.IssueServiceToken(context.Background(), fixture.environment, "UTF-8 SMTP writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
			}
			client := newSizeSMTPClient(t, server)
			if mode == "local" {
				credentials := base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + token.ID + "\x00" + secret))
				client.command("AUTH PLAIN "+credentials, 235)
			}
			client.command("MAIL FROM:<bad@example.test> SMTPUTF8=1", 501)
			client.command("RCPT TO:<not-captured@example.test>", 503)
			client.command("MAIL FROM:<مرسل@مثال.test> SMTPUTF8 BODY=8BITMIME", 250)
			client.command("RCPT TO:<مستلم@مثال.test>", 250)
			sendEnvelopeTestData(t, client, "From: <مرسل@مثال.test>\r\nTo: <مستلم@مثال.test>\r\nSubject: تجربة مسار\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\nمرحبا بالعالم")
			if mode == "local" {
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, token.ID); err != nil {
					t.Fatal(err)
				}
				client.command("MAIL FROM:<مرسل@مثال.test> SMTPUTF8 BODY=8BITMIME", 250)
				client.command("RCPT TO:<مستلم@مثال.test>", 250)
				client.command("DATA", 354)
				writer := client.conn.DotWriter()
				if _, err := io.WriteString(writer, "From: <مرسل@مثال.test>\r\nTo: <مستلم@مثال.test>\r\nSubject: Revoked\r\n\r\nbody\r\n"); err != nil {
					t.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				if _, _, err := client.conn.ReadResponse(451); err != nil {
					t.Fatalf("revoked identity accepted: %v", err)
				}
			}
			client.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures, want one", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.ReturnPath != "مرسل@مثال.test" || message.Subject != "تجربة مسار" || len(message.To) != 1 || message.To[0].Address != "مستلم@مثال.test" {
				t.Fatalf("internationalized envelope or headers changed: %v", err)
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(raw), "مرحبا بالعالم") {
				t.Fatalf("internationalized body not preserved: %v", err)
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("UTF-8 capture crossed environments")
			}
		})
	}
}

func TestSMTPUTF8PythonClientWithVerifiedSTARTTLS(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python SMTP client unavailable")
	}
	serverTLS, _ := pipeliningTLSConfigs(t)
	certificateFile := filepath.Join(t.TempDir(), "synthetic-ca.pem")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverTLS.Certificates[0].Certificate[0]})
	if err := os.WriteFile(certificateFile, certificate, 0600); err != nil {
		t.Fatal(err)
	}
	base, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := &trackedSMTPListener{Listener: base, sessionClosed: make(chan struct{})}
	observed := make(chan observedEnvelope, 1)
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, TLSConfig: serverTLS, TLSRequired: true,
		Handler: func(_ net.Addr, from string, to []string, data []byte) error {
			observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
			return nil
		}}
	done := make(chan struct{})
	go func() { _ = server.Serve(listener); close(done) }()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
		select {
		case <-listener.sessionClosed:
		case <-time.After(5 * time.Second):
			t.Error("SMTP session did not stop")
		}
	})
	script := `import email.message, smtplib, ssl, sys
message = email.message.EmailMessage()
message['From'] = 'مرسل@مثال.test'
message['To'] = 'مستلم@مثال.test'
message['Subject'] = 'تجربة العميل'
message.set_content('مرحبا بالعالم', cte='8bit')
context = ssl.create_default_context(cafile=sys.argv[2])
class SMTPWithCheckedOptions(smtplib.SMTP):
    def mail(self, sender, options=()):
        assert 'SMTPUTF8' in options and 'BODY=8BITMIME' in options
        return super().mail(sender, options)
with SMTPWithCheckedOptions('localhost', int(sys.argv[1]), timeout=5) as client:
    client.ehlo()
    client.starttls(context=context)
    assert client.ehlo()[0] == 250 and client.has_extn('smtputf8') and client.has_extn('8bitmime')
    assert client.send_message(message) == {}
`
	cmd := exec.Command(python, "-c", script, fmt.Sprint(listener.Addr().(*net.TCPAddr).Port), certificateFile)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Python SMTPUTF8 STARTTLS client failed: %v: %s", err, output)
	}
	select {
	case got := <-observed:
		if got.from != "مرسل@مثال.test" || !reflect.DeepEqual(got.to, []string{"مستلم@مثال.test"}) || !strings.Contains(got.data, "مرحبا بالعالم") {
			t.Fatal("Python SMTPUTF8 message changed in transit")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Python SMTPUTF8 capture missing")
	}
}
