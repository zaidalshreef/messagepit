package smtpd

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type recoveryClient struct {
	t      *testing.T
	conn   net.Conn
	reader *bufio.Reader
}

func newRecoveryClient(t *testing.T, srv *Server, wrap func(net.Conn) net.Conn) *recoveryClient {
	t.Helper()
	client, server := net.Pipe()
	if wrap != nil {
		server = wrap(server)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.newSession(server).serve()
	}()
	t.Cleanup(func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("SMTP test session did not stop")
		}
	})
	if err := client.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c := &recoveryClient{t: t, conn: client, reader: bufio.NewReader(client)}
	c.response("220")
	return c
}

func (c *recoveryClient) response(code string) string {
	c.t.Helper()
	line, err := c.reader.ReadString('\n')
	if err != nil {
		c.t.Fatalf("reading SMTP response: %v", err)
	}
	if !strings.HasSuffix(line, "\r\n") || len(line) < 5 || line[:3] != code {
		c.t.Fatalf("SMTP response %q, want code %s and CRLF", line, code)
	}
	return strings.TrimSuffix(line, "\r\n")
}

func (c *recoveryClient) command(command, code string) string {
	c.t.Helper()
	if _, err := fmt.Fprintf(c.conn, "%s\r\n", command); err != nil {
		c.t.Fatalf("writing synthetic SMTP command: %v", err)
	}
	return c.response(code)
}

func (c *recoveryClient) mail(from, to, body, code string) string {
	c.t.Helper()
	c.command("MAIL FROM:<"+from+">", "250")
	c.command("RCPT TO:<"+to+">", "250")
	c.command("DATA", "354")
	return c.command(body+"\r\n.", code)
}

type observedEnvelope struct {
	from     string
	to       []string
	data     string
	username string
}

func TestSMTPDataRejectionResetsTransaction(t *testing.T) {
	for _, tc := range []struct {
		name      string
		messageID bool
		auth      bool
		probe     bool
		rejection error
		wantCode  string
	}{
		{"legacy-handler", false, false, false, errors.New("synthetic storage error"), "451"},
		{"legacy-recipient-probe", false, false, true, errors.New("554 5.6.0 synthetic rejection"), "554"},
		{"message-id-handler", true, true, false, errors.New("554 5.6.0 synthetic rejection"), "554"},
		{"authenticated-recipient-probe", true, true, true, errors.New("synthetic storage error"), "451"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := make(chan observedEnvelope, 2)
			calls := 0
			receive := func(from string, to []string, data []byte, username string) error {
				observed <- observedEnvelope{from, append([]string(nil), to...), string(data), username}
				calls++
				if calls == 1 {
					return tc.rejection
				}
				return nil
			}
			srv := &Server{}
			if tc.messageID {
				srv.MsgIDHandler = func(_ net.Addr, from string, to []string, data []byte, username *string) (string, error) {
					var name string
					if username != nil {
						name = *username
					}
					return "synthetic-id", receive(from, to, data, name)
				}
			} else {
				srv.Handler = func(_ net.Addr, from string, to []string, data []byte) error {
					return receive(from, to, data, "")
				}
			}
			if tc.auth {
				srv.AuthRequired = true
				srv.AuthMechs = map[string]bool{"PLAIN": true}
				srv.AuthHandler = func(_ net.Addr, mechanism string, username, password, _ []byte) (bool, error) {
					return mechanism == "PLAIN" && string(username) == "writer" && string(password) == "synthetic-password", nil
				}
			}
			c := newRecoveryClient(t, srv, nil)
			c.command("HELO synthetic.example", "250")
			if tc.auth {
				credentials := base64.StdEncoding.EncodeToString([]byte("\x00writer\x00synthetic-password"))
				c.command("AUTH PLAIN "+credentials, "235")
			}
			c.mail("first@example.test", "old@example.test", "rejected body", tc.wantCode)
			if tc.probe {
				c.command("RCPT TO:<leak@example.test>", "503")
				c.command("DATA", "503")
			}
			c.mail("second@example.test", "new@example.test", "accepted body", "250")
			c.command("RCPT TO:<leak@example.test>", "503")
			c.command("QUIT", "221")
			first, second := <-observed, <-observed
			if first.from != "first@example.test" || !reflect.DeepEqual(first.to, []string{"old@example.test"}) || !strings.Contains(first.data, "rejected body") {
				t.Fatal("first handler call did not contain the expected synthetic envelope")
			}
			if second.from != "second@example.test" || !reflect.DeepEqual(second.to, []string{"new@example.test"}) || !strings.Contains(second.data, "accepted body") || strings.Contains(second.data, "rejected body") {
				t.Fatal("the new transaction retained data from the rejected envelope")
			}
			if tc.auth && (first.username != "writer" || second.username != "writer") {
				t.Fatal("authentication did not remain associated with both handler calls")
			}
		})
	}
}

func TestSMTPOversizeDataResetsTransaction(t *testing.T) {
	observed := make(chan observedEnvelope, 2)
	srv := &Server{MaxSize: 32, Handler: func(_ net.Addr, from string, to []string, data []byte) error {
		observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
		return nil
	}}
	c := newRecoveryClient(t, srv, nil)
	c.command("HELO synthetic.example", "250")
	c.mail("first@example.test", "old@example.test", strings.Repeat("x", 64), "552")
	c.command("RCPT TO:<leak@example.test>", "503")
	c.command("DATA", "503")
	c.mail("second@example.test", "new@example.test", "short body", "250")
	c.command("QUIT", "221")
	got := <-observed
	if got.from != "second@example.test" || !reflect.DeepEqual(got.to, []string{"new@example.test"}) || !strings.Contains(got.data, "short body") {
		t.Fatal("oversized data contaminated the next accepted envelope")
	}
	select {
	case <-observed:
		t.Fatal("oversized message reached the handler")
	default:
	}
}

func TestSMTPDataRejectedBeforeUploadKeepsTransaction(t *testing.T) {
	observed := make(chan observedEnvelope, 1)
	srv := &Server{Handler: func(_ net.Addr, from string, to []string, data []byte) error {
		observed <- observedEnvelope{from: from, to: append([]string(nil), to...), data: string(data)}
		return nil
	}}
	c := newRecoveryClient(t, srv, nil)
	c.command("HELO synthetic.example", "250")
	c.command("MAIL FROM:<sender@example.test>", "250")
	c.command("DATA", "503")
	c.command("RCPT TO:<recipient@example.test>", "250")
	c.command("DATA", "354")
	c.command("synthetic body\r\n.", "250")
	c.command("QUIT", "221")
	got := <-observed
	if got.from != "sender@example.test" || !reflect.DeepEqual(got.to, []string{"recipient@example.test"}) {
		t.Fatal("a DATA command rejected before upload discarded the active transaction")
	}
}

func TestSMTPDataHandlerErrorReplies(t *testing.T) {
	const generic = "451 4.3.5 Unable to process mail"
	for _, tc := range []struct {
		name, input, want string
	}{
		{"temporary", "451 4.3.0 temporary synthetic error", "451 4.3.0 temporary synthetic error"},
		{"permanent", "554 5.6.0 synthetic rejection", "554 5.6.0 synthetic rejection"},
		{"success", "250 2.0.0 not actually stored", generic},
		{"intermediate", "354 continue", generic},
		{"multiline", "550-continued", generic},
		{"newline", "550\n250 forged response", generic},
		{"control", "550 5.6.0 bad\rinjected", generic},
		{"invalid-utf8", "550 \xff", generic},
		{"blank", "550   ", generic},
		{"longest-valid", "550 " + strings.Repeat("x", 506), "550 " + strings.Repeat("x", 506)},
		{"overlong", "550 " + strings.Repeat("x", 507), generic},
		{"unstructured", "synthetic internal error", generic},
	} {
		for _, messageID := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/message-id-%t", tc.name, messageID), func(t *testing.T) {
				srv := &Server{}
				if messageID {
					srv.MsgIDHandler = func(net.Addr, string, []string, []byte, *string) (string, error) {
						return "", errors.New(tc.input)
					}
				} else {
					srv.Handler = func(net.Addr, string, []string, []byte) error { return errors.New(tc.input) }
				}
				c := newRecoveryClient(t, srv, nil)
				c.command("HELO synthetic.example", "250")
				got := c.mail("sender@example.test", "recipient@example.test", "synthetic body", tc.want[:3])
				if got != tc.want {
					t.Fatalf("SMTP error reply %q, want %q", got, tc.want)
				}
				c.command("QUIT", "221")
			})
		}
	}
}

func TestSMTPDataHandlerServiceClosingEndsSession(t *testing.T) {
	srv := &Server{MsgIDHandler: func(net.Addr, string, []string, []byte, *string) (string, error) {
		return "", errors.New("421 4.3.2 synthetic shutdown")
	}}
	c := newRecoveryClient(t, srv, nil)
	c.command("HELO synthetic.example", "250")
	if got := c.mail("sender@example.test", "recipient@example.test", "synthetic body", "421"); got != "421 4.3.2 synthetic shutdown" {
		t.Fatalf("service-closing response %q", got)
	}
	assertRecoveryConnectionClosed(t, c)
}

func assertRecoveryConnectionClosed(t *testing.T, c *recoveryClient) {
	t.Helper()
	if _, err := io.WriteString(c.conn, "NOOP\r\n"); err != nil {
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("writing after closure: %v", err)
		}
		return
	}
	line, err := c.reader.ReadString('\n')
	if !errors.Is(err, io.EOF) {
		t.Fatalf("expected closed SMTP connection, got %q, %v", line, err)
	}
}

type interruptedDataConn struct {
	net.Conn
	fail atomic.Bool
}

func (c *interruptedDataConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.fail.Swap(false) {
		return n, errors.New("synthetic interrupted read")
	}
	return n, err
}

func TestSMTPInterruptedDataClosesConnection(t *testing.T) {
	var interrupted *interruptedDataConn
	called := make(chan struct{}, 1)
	srv := &Server{Handler: func(net.Addr, string, []string, []byte) error {
		called <- struct{}{}
		return nil
	}}
	c := newRecoveryClient(t, srv, func(conn net.Conn) net.Conn {
		interrupted = &interruptedDataConn{Conn: conn}
		return interrupted
	})
	c.command("HELO synthetic.example", "250")
	c.command("MAIL FROM:<sender@example.test>", "250")
	c.command("RCPT TO:<recipient@example.test>", "250")
	c.command("DATA", "354")
	interrupted.fail.Store(true)
	if _, err := io.WriteString(c.conn, "partial body"); err != nil {
		t.Fatal(err)
	}
	c.response("451")
	assertRecoveryConnectionClosed(t, c)
	select {
	case <-called:
		t.Fatal("interrupted data reached the handler")
	default:
	}
}
