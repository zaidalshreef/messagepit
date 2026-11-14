package smtpd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func syntheticSMTPGreetingPeer(listener net.Listener, rejected, recovered chan<- error) {
	defer close(rejected)
	defer close(recovered)
	serve := func(reject bool) error {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}
		reader := bufio.NewReader(conn)
		exchange := func(verb, reply string) error {
			line, err := reader.ReadString('\n')
			if err != nil || !strings.HasPrefix(line, verb+" ") {
				return fmt.Errorf("expected %s greeting", verb)
			}
			_, err = io.WriteString(conn, reply+"\r\n")
			return err
		}
		if _, err := io.WriteString(conn, "220 synthetic.example ESMTP\r\n"); err != nil {
			return err
		}
		if reject {
			if err := exchange("EHLO", "500 synthetic rejection"); err != nil {
				return err
			}
			if err := exchange("HELO", "500 synthetic rejection"); err != nil {
				return err
			}
			if _, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
				return errors.New("connection remained open after greeting failure")
			}
			return nil
		}
		if err := exchange("EHLO", "250 synthetic.example"); err != nil {
			return err
		}
		for _, command := range []struct{ want, reply string }{{"NOOP\r\n", "250 OK"}, {"QUIT\r\n", "221 bye"}} {
			line, err := reader.ReadString('\n')
			if err != nil || line != command.want {
				return errors.New("successful client did not complete its test commands")
			}
			if _, err := io.WriteString(conn, command.reply+"\r\n"); err != nil {
				return err
			}
		}
		return nil
	}
	rejected <- serve(true)
	recovered <- serve(false)
}

type outgoingSMTPConstructor struct {
	name    string
	connect func(string, bool) (*smtp.Client, error)
}

func outgoingSMTPConstructors() []outgoingSMTPConstructor {
	return []outgoingSMTPConstructor{
		{"relay", func(addr string, startTLS bool) (*smtp.Client, error) {
			return createRelaySMTPClient(config.SMTPRelayConfigStruct{Host: "127.0.0.1", STARTTLS: startTLS}, addr)
		}},
		{"forward", func(addr string, startTLS bool) (*smtp.Client, error) {
			return createForwardingSMTPClient(config.SMTPForwardConfigStruct{Host: "127.0.0.1", STARTTLS: startTLS}, addr)
		}},
	}
}

func TestSMTPOutgoingGreetingFailureClosesConnection(t *testing.T) {
	for _, tc := range outgoingSMTPConstructors() {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = listener.Close() })
			rejected, recovered := make(chan error, 1), make(chan error, 1)
			go syntheticSMTPGreetingPeer(listener, rejected, recovered)
			client, err := tc.connect(listener.Addr().String(), false)
			if err == nil || client != nil {
				if client != nil {
					_ = client.Close()
				}
				t.Fatal("rejected SMTP greeting unexpectedly succeeded")
			}
			if err := <-rejected; err != nil {
				t.Error(err)
			}
			client, err = tc.connect(listener.Addr().String(), false)
			if err != nil {
				t.Fatal("SMTP retry did not connect")
			}
			defer client.Close()
			if err := client.Noop(); err != nil {
				t.Fatal("SMTP retry was not usable")
			}
			if err := client.Quit(); err != nil {
				t.Fatal("SMTP retry did not quit cleanly")
			}
			if err := <-recovered; err != nil {
				t.Error(err)
			}
		})
	}
}

func TestSMTPOutgoingSTARTTLSFailureDoesNotDowngrade(t *testing.T) {
	for _, tc := range outgoingSMTPConstructors() {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = listener.Close() })
			done := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					done <- err
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(time.Second))
				reader := bufio.NewReader(conn)
				if _, err := io.WriteString(conn, "220 synthetic.example ESMTP\r\n"); err != nil {
					done <- err
					return
				}
				line, err := reader.ReadString('\n')
				if err != nil || !strings.HasPrefix(line, "EHLO ") {
					done <- errors.New("expected EHLO")
					return
				}
				if _, err := io.WriteString(conn, "250-synthetic.example\r\n250 STARTTLS\r\n"); err != nil {
					done <- err
					return
				}
				line, err = reader.ReadString('\n')
				if err != nil || line != "STARTTLS\r\n" {
					done <- errors.New("expected STARTTLS before further commands")
					return
				}
				if _, err := io.WriteString(conn, "454 TLS temporarily unavailable\r\n"); err != nil {
					done <- err
					return
				}
				if _, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
					done <- errors.New("failed STARTTLS connection remained open or sent further commands")
					return
				}
				done <- nil
			}()
			client, err := tc.connect(listener.Addr().String(), true)
			if err == nil || client != nil {
				if client != nil {
					_ = client.Close()
				}
				t.Fatal("failed STARTTLS unexpectedly succeeded")
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
