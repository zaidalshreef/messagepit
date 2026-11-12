package server

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/smtpd"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/server/apiv1"
	"github.com/gorilla/mux"
)

func TestReleaseRemovesAllBlindRecipientHeaders(t *testing.T) {
	setup()
	defer storage.Close()
	oldRelay, oldDemo := config.SMTPRelayConfig, config.DemoMode
	t.Cleanup(func() { config.SMTPRelayConfig, config.DemoMode = oldRelay, oldDemo })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	type delivery struct {
		from string
		to   []string
		data []byte
	}
	received := make(chan delivery, 2)
	receiver := &smtpd.Server{Hostname: "localhost", DisableReverseDNS: true, Timeout: 5 * time.Second,
		Handler: func(_ net.Addr, from string, to []string, data []byte) error {
			received <- delivery{from, append([]string(nil), to...), append([]byte(nil), data...)}
			return nil
		},
	}
	finished := make(chan error, 1)
	go func() { finished <- receiver.Serve(listener) }()
	defer func() {
		_ = receiver.Close()
		_ = listener.Close()
		<-finished
	}()
	config.DemoMode = false
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}

	for _, tc := range []struct{ name, ending string }{{"CRLF", "\r\n"}, {"LF", "\n"}} {
		t.Run(tc.name, func(t *testing.T) {
			message := []byte(strings.Join([]string{
				"From: sender@example.test", "To: visible@example.test", "Bcc: first@example.test,",
				" second@example.test", "bCC: third@example.test", "Subject: Synthetic release", "",
				"Body retains Bcc: harmless text", "",
			}, tc.ending))
			id, err := storage.Store(&message, nil)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/release", strings.NewReader(`{"To":["receiver@example.test"]}`))
			request = mux.SetURLVars(request, map[string]string{"id": id})
			response := httptest.NewRecorder()
			apiv1.ReleaseMessage(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("release failed: %d %s", response.Code, response.Body.String())
			}
			select {
			case result := <-received:
				if result.from != "sender@example.test" || !reflect.DeepEqual(result.to, []string{"receiver@example.test"}) {
					t.Fatalf("unexpected synthetic SMTP envelope: from=%q to=%q", result.from, result.to)
				}
				parsed, err := mail.ReadMessage(bytes.NewReader(result.data))
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(parsed.Body)
				if err != nil || len(parsed.Header["Bcc"]) != 0 || !strings.Contains(string(body), "Body retains Bcc: harmless text") {
					t.Fatalf("released message retained Bcc or lost its body: Bcc=%q err=%v", parsed.Header["Bcc"], err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("local SMTP receiver did not receive the release")
			}
		})
	}
}
