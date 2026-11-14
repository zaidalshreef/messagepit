package server

import (
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/smtpd"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/server/apiv1"
	"github.com/gorilla/mux"
)

type releaseCountingListener struct {
	net.Listener
	accepted atomic.Int32
}

func (l *releaseCountingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err == nil {
		l.accepted.Add(1)
	}
	return conn, err
}

func TestReleaseRejectsUnenforceableDeliverySecurity(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "release.db"))
	oldTenant := config.TenantID
	config.TenantID = ""
	t.Cleanup(func() { config.TenantID = oldTenant })
	setup()
	defer storage.Close()
	oldRelay, oldDemo := config.SMTPRelayConfig, config.DemoMode
	t.Cleanup(func() { config.SMTPRelayConfig, config.DemoMode = oldRelay, oldDemo })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	counting := &releaseCountingListener{Listener: listener}
	delivered := make(chan struct{}, 8)
	receiver := &smtpd.Server{Hostname: "localhost", DisableReverseDNS: true, Timeout: 5 * time.Second,
		Handler: func(_ net.Addr, _ string, _ []string, _ []byte) error { delivered <- struct{}{}; return nil },
	}
	finished := make(chan error, 1)
	go func() { finished <- receiver.Serve(counting) }()
	defer func() { _ = receiver.Close(); _ = listener.Close(); <-finished }()
	config.DemoMode = false
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}

	yes, no := true, false
	for _, tc := range []struct {
		name        string
		header      string
		security    *storage.EmailDeliverySecurity
		unavailable bool
	}{
		{name: "requested TLS in capture metadata", security: &storage.EmailDeliverySecurity{RequireTLS: &yes}},
		{name: "explicit false in capture metadata", security: &storage.EmailDeliverySecurity{DKIM: &no}},
		{name: "unavailable capture metadata", unavailable: true},
		{name: "legacy raw header", header: "X-Mailgun-Require-TLS: yes\r\n"},
		{name: "unsupported secondary signing header", header: "X-Mailgun-Secondary-DKIM: example.test/s1\r\n"},
		{name: "ambiguous raw headers", header: "X-Mailgun-Dkim: yes\r\nX-Mailgun-Dkim: no\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\n" + tc.header + "\r\nBody")
			id, err := storage.StoreStandaloneEmailCapture(storage.EmailCapture{Body: raw, DeliverySecurity: tc.security, DeliverySecurityUnavailable: tc.unavailable}, nil)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/release", strings.NewReader(`{"To":["receiver@example.test"]}`))
			request = mux.SetURLVars(request, map[string]string{"id": id})
			response := httptest.NewRecorder()
			apiv1.ReleaseMessage(response, request)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "cannot be enforced") {
				t.Fatalf("requested setting was not rejected: status=%d body=%q", response.Code, response.Body.String())
			}
			if counting.accepted.Load() != 0 {
				t.Fatal("an SMTP connection occurred for a message with unenforceable delivery settings")
			}
		})
	}

	// A normal message can still be explicitly released through the configured relay.
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Control\r\n\r\nBody")
	id, err := storage.StoreStandaloneEmailCapture(storage.EmailCapture{Body: raw}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// If stored metadata cannot be decoded, do not guess that no request exists.
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var originalMetadata string
	if err := db.QueryRow(`SELECT Metadata FROM mailbox WHERE ID = ?`, id).Scan(&originalMetadata); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata = ? WHERE ID = ?`, `{"DeliverySecurity":{"require_tls":"invalid"}}`, id); err != nil {
		t.Fatal(err)
	}
	release := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/release", strings.NewReader(`{"To":["receiver@example.test"]}`))
		request = mux.SetURLVars(request, map[string]string{"id": id})
		response := httptest.NewRecorder()
		apiv1.ReleaseMessage(response, request)
		return response
	}
	response := release()
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Unable to inspect") || counting.accepted.Load() != 0 {
		t.Fatalf("unreadable metadata did not fail closed: status=%d connections=%d", response.Code, counting.accepted.Load())
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata = ? WHERE ID = ?`, originalMetadata, id); err != nil {
		t.Fatal(err)
	}
	response = release()
	if response.Code != http.StatusOK {
		t.Fatalf("ordinary release failed: %d %s", response.Code, response.Body.String())
	}
	select {
	case <-delivered:
	case <-time.After(5 * time.Second):
		t.Fatal("ordinary release did not reach the local receiver")
	}
}
