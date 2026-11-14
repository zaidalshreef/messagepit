package smtpd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func smtpConnectionObserver(t *testing.T) (int, <-chan struct{}) {
	t.Helper()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	observed := make(chan struct{}, 32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			observed <- struct{}{}
			_ = connection.Close()
		}
	}()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	return listener.Addr().(*net.TCPAddr).Port, observed
}

func noSMTPConnections(t *testing.T, relay, forward <-chan struct{}) {
	t.Helper()
	select {
	case <-relay:
		t.Fatal("message contacted the local relay")
	case <-forward:
		t.Fatal("message contacted the local forwarder")
	case <-time.After(150 * time.Millisecond):
	}
}

func expectSMTPConnection(t *testing.T, observed <-chan struct{}) {
	t.Helper()
	select {
	case <-observed:
	case <-time.After(time.Second):
		t.Fatal("message did not use its configured local SMTP path")
	}
}

func TestSMTPDropPreventsAutomaticConnections(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	oldRelay, oldPolicy := config.SMTPRelayConfig, config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.SMTPRelayConfig, config.ScopedEmailCallbackPolicyFile = oldRelay, oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	relayPort, relay := smtpConnectionObserver(t)
	forwardPort, forward := smtpConnectionObserver(t)
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
	config.SMTPRelayAll = true
	config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
	for _, header := range []string{
		"X-Mailgun-Drop-Message: yes\r\n",
		"x-mailgun-drop-message:  YeS \t\r\n",
	} {
		id, err := fixture.send(header)
		if err != nil || id == "" {
			t.Fatalf("test-mode capture failed: %v", err)
		}
		raw, err := storage.GetMessageRaw(id)
		if err != nil || !strings.Contains(strings.ToLower(string(raw)), "x-mailgun-drop-message:") {
			t.Fatal("test-mode SMTP header was not retained")
		}
		noSMTPConnections(t, relay, forward)
	}
	count := storage.CountTotal()
	for _, header := range []string{
		"X-Mailgun-Drop-Message: yes\r\nx-MAILGUN-DROP-MESSAGE: no\r\n",
		"X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Drop-Message: yes\r\n",
		"X-Mailgun-Drop-Message: yes, no\r\n",
		"X-Mailgun-Drop-Message: \r\n",
		"X-Mailgun-Drop-Message: maybe\r\n",
		"X-Mailgun-Drop-Message: true\r\n",
		"X-Mailgun-Drop-Message: no\u00a0\r\n",
	} {
		if id, err := fixture.send(header); id != "" || err == nil || !strings.HasPrefix(err.Error(), "550 ") {
			t.Fatalf("ambiguous drop header was not rejected: %v", err)
		}
		noSMTPConnections(t, relay, forward)
	}
	if storage.CountTotal() != count {
		t.Fatal("invalid drop headers produced captures")
	}
	for _, header := range []string{"", "X-Mailgun-Drop-Message: no\r\n", "X-Mailgun-Drop-Message: PASS\r\n"} {
		if id, err := fixture.send(header); err != nil || id == "" {
			t.Fatalf("normal SMTP capture failed: %v", err)
		}
		expectSMTPConnection(t, relay)
		expectSMTPConnection(t, forward)
	}
	config.SMTPRelayAll = false
	config.SMTPRelayMatchingRegexp = regexp.MustCompile(`@example\.test$`)
	if id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\n"); err != nil || id == "" {
		t.Fatalf("matching-relay test capture failed: %v", err)
	}
	noSMTPConnections(t, relay, forward)
	if id, err := fixture.send(""); err != nil || id == "" {
		t.Fatalf("matching-relay normal capture failed: %v", err)
	}
	expectSMTPConnection(t, relay)
	expectSMTPConnection(t, forward)
}

func TestSMTPDropIndividualAutomaticPaths(t *testing.T) {
	for _, mode := range []string{"relay-all", "relay-matching", "forward"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, "standalone")
			oldRelay := config.SMTPRelayConfig
			t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
			relayPort, relay := smtpConnectionObserver(t)
			forwardPort, forward := smtpConnectionObserver(t)
			config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
			switch mode {
			case "relay-all":
				config.SMTPRelayAll = true
			case "relay-matching":
				config.SMTPRelayMatchingRegexp = regexp.MustCompile(`@example\.test$`)
			case "forward":
				config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
			}
			if id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\n"); err != nil || id == "" {
				t.Fatalf("test-mode capture failed: %v", err)
			}
			noSMTPConnections(t, relay, forward)
			if id, err := fixture.send("X-Mailgun-Drop-Message: no, yes\r\n"); id != "" || err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("ambiguous header was not rejected: %v", err)
			}
			noSMTPConnections(t, relay, forward)
			if id, err := fixture.send("X-Mailgun-Drop-Message: no\r\n"); err != nil || id == "" {
				t.Fatalf("normal capture failed: %v", err)
			}
			if mode == "forward" {
				expectSMTPConnection(t, forward)
				noSMTPConnections(t, relay, nil)
			} else {
				expectSMTPConnection(t, relay)
				noSMTPConnections(t, nil, forward)
			}
		})
	}
}

func TestSMTPDropOverSMTPData(t *testing.T) {
	newSMTPScheduleFixture(t, "standalone")
	oldRelay := config.SMTPRelayConfig
	t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
	relayPort, relay := smtpConnectionObserver(t)
	forwardPort, forward := smtpConnectionObserver(t)
	config.SMTPRelayAll = true
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
	config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler}
	clientConn, serverConn := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); server.newSession(serverConn).serve() }()
	t.Cleanup(func() { _ = clientConn.Close(); <-done })
	client, err := smtp.NewClient(clientConn, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	send := func(headers string) error {
		if err := client.Mail("sender@example.test"); err != nil {
			return err
		}
		if err := client.Rcpt("recipient@example.test"); err != nil {
			return err
		}
		writer, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := io.WriteString(writer, "From: sender@example.test\r\nTo: recipient@example.test\r\n"+headers+"\r\nSynthetic body\r\n"); err != nil {
			return err
		}
		return writer.Close()
	}
	if err := send("X-Mailgun-Drop-Message: yes\r\n"); err != nil {
		t.Fatalf("SMTP test-mode message failed: %v", err)
	}
	noSMTPConnections(t, relay, forward)
	err = send("X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Drop-Message: no\r\n")
	var smtpErr *textproto.Error
	if !errors.As(err, &smtpErr) || smtpErr.Code != 550 {
		t.Fatalf("ambiguous SMTP DATA response = %v", err)
	}
	noSMTPConnections(t, relay, forward)
	if err := send("X-Mailgun-Drop-Message: no\r\n"); err != nil {
		t.Fatalf("SMTP did not recover after rejection: %v", err)
	}
	expectSMTPConnection(t, relay)
	expectSMTPConnection(t, forward)
	if storage.CountTotal() != 2 {
		t.Fatal("SMTP DATA captures did not match accepted messages")
	}
	_ = client.Quit()
}

func TestSMTPDropCaptureOnlyPreservesHeadersAndAuthorization(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldPolicy, oldRelay := config.ScopedEmailCallbackPolicyFile, config.SMTPRelayConfig
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile, config.SMTPRelayConfig = oldPolicy, oldRelay })
			config.ScopedEmailCallbackPolicyFile = ""
			var relay, forward <-chan struct{}
			if mode != "standalone" {
				relayPort, relayObserver := smtpConnectionObserver(t)
				forwardPort, forwardObserver := smtpConnectionObserver(t)
				relay, forward = relayObserver, forwardObserver
				config.SMTPRelayAll = true
				config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
				config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
			}
			for _, header := range []string{
				"X-Mailgun-Drop-Message: yes\r\n",
				"X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Drop-Message: no\r\n",
				"X-Mailgun-Drop-Message: invalid\r\n",
			} {
				id, err := fixture.send(header)
				if err != nil || id == "" {
					t.Fatalf("capture-only SMTP request failed: %v", err)
				}
				raw, err := storage.GetMessageRaw(id)
				if err != nil || !strings.Contains(string(raw), header) {
					t.Fatal("capture did not retain the original header")
				}
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
			if mode != "standalone" {
				noSMTPConnections(t, relay, forward)
			}
			if mode == "local" {
				viewer, _, err := storage.IssueServiceToken(context.Background(), fixture.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				message := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nX-Mailgun-Drop-Message: yes\r\n\r\nSynthetic")
				username := "mpt_" + viewer.ID
				if _, err := mailHandler(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, message, &username); !errors.Is(err, serviceauth.ErrUnauthorized) {
					t.Fatalf("viewer send returned %v", err)
				}
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, fixture.token.ID); err != nil {
					t.Fatal(err)
				}
				username = "mpt_" + fixture.token.ID
				if _, err := mailHandler(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, message, &username); !errors.Is(err, serviceauth.ErrUnauthorized) {
					t.Fatalf("revoked send returned %v", err)
				}
			}
		})
	}
}

func TestSMTPDropPreservesCallbacks(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	policy := fmt.Sprintf(`{"targets":[{"environment_id":%q,"url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`, fixture.environment)
	config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
		t.Fatal(err)
	}
	if id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\n"); err != nil || id == "" {
		t.Fatalf("test-mode capture failed: %v", err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient IN (?, ?)`, "recipient@example.test", "blind@example.test").Scan(&count); err != nil || count != 2 {
		t.Fatalf("callback queue changed: %d, %v", count, err)
	}
}

func TestSMTPDropScheduledAndPersonalizedCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			config.ScopedEmailCallbackPolicyFile = ""
			due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
			id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Deliver-By: " + due + "\r\n")
			if err != nil || id == "" {
				t.Fatalf("scheduled test-mode message failed: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
			if err != nil || len(queued) != 1 || queued[0].ID != id || len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("test-mode schedule did not follow the existing queue")
			}
			header := smtpRecipientVariablesHeader() + "X-Mailgun-Drop-Message: yes\r\n"
			if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"}); err != nil {
				t.Fatalf("personalized test-mode capture failed: %v", err)
			}
			header = smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}}}) + "X-Mailgun-Drop-Message: yes\r\n"
			if _, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
				t.Fatalf("SMTP API test-mode capture failed: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 4 {
				t.Fatalf("personalized test-mode captures=%d", len(items))
			}
			for _, item := range items {
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || !strings.Contains(strings.ToLower(string(raw)), "x-mailgun-drop-message: yes") {
					t.Fatal("personalized capture lost test-mode header")
				}
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("personalized capture crossed environments")
			}
		})
	}
}

func TestSMTPDropScheduledCaptureAfterRestart(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Deliver-By: " + due + "\r\n")
	if err != nil {
		t.Fatal(err)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for {
		items := smtpAPIMessages(t, fixture.environment)
		if len(items) == 1 {
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(raw), "X-Mailgun-Drop-Message: yes") {
				t.Fatal("scheduled capture lost test-mode header")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled capture was not released")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSMTPDropKeepsRelaySchedulingAndPersonalizationRestrictions(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	oldRelay := config.SMTPRelayConfig
	t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
	relayPort, relay := smtpConnectionObserver(t)
	forwardPort, forward := smtpConnectionObserver(t)
	config.SMTPRelayAll = true
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
	config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	if _, err := fixture.send("X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Deliver-By: " + due + "\r\n"); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("scheduled relay restriction changed: %v", err)
	}
	if _, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader()+"X-Mailgun-Drop-Message: yes\r\n", []string{"alice@example.test", "badr@example.test"}); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("personalized relay restriction changed: %v", err)
	}
	noSMTPConnections(t, relay, forward)
	if storage.CountTotal() != 0 {
		t.Fatal("rejected scheduled or personalized request left a capture")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER fail_drop_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\n"); err == nil || id != "" || storage.CountTotal() != 0 {
		t.Fatal("failed test-mode capture was reported as successful")
	}
	noSMTPConnections(t, relay, forward)
	if _, err := db.Exec(`DROP TRIGGER fail_drop_capture`); err != nil {
		t.Fatal(err)
	}
	if id, err := fixture.send("X-Mailgun-Drop-Message: yes\r\n"); err != nil || id == "" {
		t.Fatalf("test-mode capture did not recover: %v", err)
	}
	noSMTPConnections(t, relay, forward)
}

func TestSMTPDropContainerHeaders(t *testing.T) {
	for _, mode := range []string{"standalone", "open"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldRelay := config.SMTPRelayConfig
			t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
			relayPort, relay := smtpConnectionObserver(t)
			forwardPort, forward := smtpConnectionObserver(t)
			config.SMTPRelayAll = true
			config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
			config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: forwardPort, To: "sink@example.test"}
			variables := `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`
			inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\nX-Mailgun-Drop-Message: no\r\nContent-Type: text/plain\r\n\r\nHello %recipient.name%\r\n"
			raw := smtpVariableContainerWithMessage("X-Mailgun-Drop-Message: yes\r\n", variables, inner)
			_, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"alice@example.test", "bob@example.test"}, raw, nil, fixture.environment, fixture.token)
			if mode == "standalone" {
				if err == nil || !strings.Contains(err.Error(), "invalid test-mode header") || storage.CountTotal() != 0 {
					t.Fatalf("ambiguous wrapped headers were not rejected: %v", err)
				}
			} else {
				if err != nil || len(smtpAPIMessages(t, fixture.environment)) != 2 {
					t.Fatalf("capture-only wrapped headers were rejected: %v", err)
				}
			}
			noSMTPConnections(t, relay, forward)
		})
	}
}
