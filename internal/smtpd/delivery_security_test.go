package smtpd

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPDeliverySecurityRejectsAutomaticRelay(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	oldRelay := config.SMTPRelayConfig
	t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
	relayPort, relay := smtpConnectionObserver(t)
	config.SMTPRelayAll = true
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: relayPort}
	id, err := fixture.send("X-Mailgun-Require-TLS: yes\r\n")
	if err == nil || !strings.HasPrefix(err.Error(), "550 ") || id != "" {
		t.Fatalf("security request was not rejected before automatic relay: id=%q err=%v", id, err)
	}
	noSMTPConnections(t, relay, nil)
	if storage.CountTotal() != 0 {
		t.Fatal("rejected security request left a capture")
	}
}

func TestSMTPDeliverySecurityHeaderPresence(t *testing.T) {
	for _, tc := range []struct {
		headers string
		want    bool
	}{
		{"", false},
		{"x-mailgun-require-tls: no\r\n", true},
		{"X-Mailgun-Skip-Verification: false\r\n", true},
		{"X-Mailgun-DKIM: invalid\r\n", true},
		{"X-Mailgun-Secondary-DKIM: \r\n", true},
		{"X-Mailgun-Secondary-DKIM-Public: synthetic\r\n", true},
		{"X-Mailgun-Require-TLS: yes\r\nX-Mailgun-Require-TLS: no\r\n", true},
	} {
		message, err := mail.ReadMessage(strings.NewReader(tc.headers + "\r\nbody"))
		if err != nil {
			t.Fatal(err)
		}
		if got := HasDeliverySecurityHeaders(message.Header); got != tc.want {
			t.Fatalf("header presence=%v, want %v", got, tc.want)
		}
	}
}

func TestSMTPDeliverySecurityAutomaticDeliveryBoundaries(t *testing.T) {
	for _, mode := range []string{"relay-all", "relay-matching", "forward"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, "standalone")
			oldRelay := config.SMTPRelayConfig
			t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
			port, observed := smtpConnectionObserver(t)
			switch mode {
			case "relay-all":
				config.SMTPRelayAll = true
				config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: port}
			case "relay-matching":
				config.SMTPRelayMatchingRegexp = regexp.MustCompile(`does-not-match$`)
				config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: port}
			case "forward":
				config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: "127.0.0.1", Port: port, To: "sink@example.test"}
			}
			for _, header := range []string{
				"X-Mailgun-Require-TLS: no\r\n",
				"X-Mailgun-Skip-Verification: true\r\n",
				"X-Mailgun-DKIM: invalid\r\n",
				"X-Mailgun-Require-TLS: yes\u00a0\r\n",
				"X-Mailgun-DKIM: yes\r\nx-mailgun-dkim: no\r\n",
				"X-Mailgun-Secondary-DKIM: \r\n",
				"X-Mailgun-Secondary-DKIM-Public: synthetic\r\n",
			} {
				if id, err := fixture.send(header); id != "" || err == nil || !strings.HasPrefix(err.Error(), "550 ") {
					t.Fatalf("delivery option was not rejected: %v", err)
				}
				noSMTPConnections(t, observed, nil)
			}
			if storage.CountTotal() != 0 {
				t.Fatal("rejected security options left captures")
			}
			for _, header := range []string{
				"X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Require-TLS: yes\r\n",
				"X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Secondary-DKIM: synthetic\r\n",
			} {
				id, err := fixture.send(header)
				if err != nil || id == "" {
					t.Fatalf("test-mode security capture failed: %v", err)
				}
				noSMTPConnections(t, observed, nil)
			}
			if id, err := fixture.send(""); err != nil || id == "" {
				t.Fatalf("ordinary capture failed after rejection: %v", err)
			}
			if mode == "relay-matching" {
				noSMTPConnections(t, observed, nil)
				config.SMTPRelayMatchingRegexp = regexp.MustCompile(`@example\.test$`)
				if id, err := fixture.send(""); err != nil || id == "" {
					t.Fatalf("matching relay recovery failed: %v", err)
				}
			}
			expectSMTPConnection(t, observed)
		})
	}
}

func TestSMTPDeliverySecurityCaptureModesAndAuthorization(t *testing.T) {
	yes, no := true, false
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			for _, tc := range []struct {
				headers     string
				want        *storage.EmailDeliverySecurity
				unavailable bool
			}{
				{"", nil, false},
				{"X-Mailgun-Require-TLS: YES\r\nX-Mailgun-Skip-Verification: false\r\nX-Mailgun-DKIM: no\r\n", &storage.EmailDeliverySecurity{RequireTLS: &yes, SkipTLSVerification: &no, DKIM: &no}, false},
				{"X-Mailgun-Require-TLS: no\r\nX-Mailgun-Require-TLS: yes\r\n", nil, true},
				{"X-Mailgun-Skip-Verification: unsupported\r\n", nil, true},
				{"X-Mailgun-Require-TLS: yes\u00a0\r\n", nil, true},
				{"X-Mailgun-Secondary-DKIM-Public: test\r\n", nil, true},
			} {
				id, err := fixture.send(tc.headers)
				if err != nil || id == "" {
					t.Fatalf("capture failed: %v", err)
				}
				message, err := storage.ReadMessage(id)
				if err != nil || !reflect.DeepEqual(message.DeliverySecurity, tc.want) || message.DeliverySecurityUnavailable != tc.unavailable {
					t.Fatalf("delivery declarations mismatch: %v", err)
				}
				raw, err := storage.GetMessageRaw(id)
				if err != nil || !strings.Contains(string(raw), tc.headers) || !strings.Contains(string(raw), "Synthetic body") {
					t.Fatal("original security headers or message body changed")
				}
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("capture crossed environments")
			}
			if mode == "local" {
				viewer, _, err := storage.IssueServiceToken(context.Background(), fixture.environment, "security viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				raw := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nX-Mailgun-Require-TLS: yes\r\n\r\nSynthetic")
				username := "mpt_" + viewer.ID
				if _, err := mailHandler(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, raw, &username); !errors.Is(err, serviceauth.ErrUnauthorized) {
					t.Fatalf("viewer accepted: %v", err)
				}
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, fixture.token.ID); err != nil {
					t.Fatal(err)
				}
				username = "mpt_" + fixture.token.ID
				if _, err := mailHandler(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, raw, &username); !errors.Is(err, serviceauth.ErrUnauthorized) {
					t.Fatalf("revoked token accepted: %v", err)
				}
			}
		})
	}
}

func TestSMTPDeliverySecurityPersonalizedAndSMTPAPI(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			variables := "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\",\"id\":1,\"tls\":\"yes\"},\r\n" +
				" \"badr@example.test\":{\"name\":\"Badr\",\"id\":2,\"tls\":\"no\"}}\r\n"
			header := variables + "X-Mailgun-Require-TLS: %recipient.tls%\r\n"
			if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"}); err != nil {
				t.Fatal(err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("personalized captures=%d", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || message.DeliverySecurity == nil || message.DeliverySecurity.RequireTLS == nil || message.DeliverySecurityUnavailable {
					t.Fatalf("personalized setting missing: %v", err)
				}
				want := message.To[0].Address == "alice@example.test"
				if *message.DeliverySecurity.RequireTLS != want {
					t.Fatal("personalized settings did not follow the actual recipient header")
				}
			}
			header = smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "two@example.test"}, "sub": map[string][]string{"-name-": {"One", "Two"}}}) + "X-Mailgun-DKIM: no\r\n"
			if _, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
				t.Fatal(err)
			}
			items = smtpAPIMessages(t, fixture.environment)
			if len(items) != 4 {
				t.Fatalf("total captures=%d", len(items))
			}
			var expanded int
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if message.DeliverySecurity != nil && message.DeliverySecurity.DKIM != nil {
					expanded++
					if *message.DeliverySecurity.DKIM || message.DeliverySecurityUnavailable {
						t.Fatal("SMTP API option changed")
					}
				}
			}
			if expanded != 2 {
				t.Fatal("SMTP API expansion lost security options")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("expanded captures crossed environments")
			}
		})
	}
}

func TestSMTPDeliverySecurityContainerConflicts(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	inner := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: hello\r\nX-Mailgun-Require-TLS: no\r\nContent-Type: text/plain\r\n\r\nHello\r\n"
	variables := `{"alice@example.test":{},"bob@example.test":{}}`
	raw := smtpVariableContainerWithMessage("X-Mailgun-Require-TLS: yes\r\n", variables, inner)
	if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"alice@example.test", "bob@example.test"}, raw, nil, fixture.environment, fixture.token); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("container captures=%d", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !message.DeliverySecurityUnavailable || message.DeliverySecurity != nil {
			t.Fatalf("outer/inner conflict was not marked unavailable: %v", err)
		}
	}
}

func TestSMTPDeliverySecurityScheduledRestart(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
			id, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\nX-Mailgun-Require-TLS: yes\r\nX-Mailgun-DKIM: no\r\n")
			if err != nil || id == "" {
				t.Fatalf("scheduled capture failed: %v", err)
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
					message, err := storage.ReadMessage(items[0].ID)
					if err != nil || message.DeliverySecurity == nil || message.DeliverySecurity.RequireTLS == nil || !*message.DeliverySecurity.RequireTLS || message.DeliverySecurity.DKIM == nil || *message.DeliverySecurity.DKIM || message.DeliverySecurityUnavailable {
						t.Fatalf("scheduled security options were lost: %v", err)
					}
					raw, err := storage.GetMessageRaw(items[0].ID)
					if err != nil || !strings.Contains(string(raw), "X-Mailgun-Require-TLS: yes") {
						t.Fatal("scheduled MIME header was lost")
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("scheduled security capture was not released")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("scheduled capture crossed environments")
			}
		})
	}
}

func TestSMTPDeliverySecurityOverSMTPData(t *testing.T) {
	newSMTPScheduleFixture(t, "standalone")
	oldRelay := config.SMTPRelayConfig
	t.Cleanup(func() { config.SMTPRelayConfig = oldRelay })
	port, observed := smtpConnectionObserver(t)
	config.SMTPRelayAll = true
	config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: "127.0.0.1", Port: port}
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
	var smtpErr *textproto.Error
	if err := send("X-Mailgun-Require-TLS: yes\r\n"); !errors.As(err, &smtpErr) || smtpErr.Code != 550 {
		t.Fatalf("SMTP DATA security response=%v", err)
	}
	noSMTPConnections(t, observed, nil)
	if storage.CountTotal() != 0 {
		t.Fatal("rejected DATA created a capture")
	}
	if err := send("X-Mailgun-Drop-Message: yes\r\nX-Mailgun-Require-TLS: yes\r\n"); err != nil {
		t.Fatalf("test-mode DATA failed after rejection: %v", err)
	}
	noSMTPConnections(t, observed, nil)
	if err := send(""); err != nil {
		t.Fatalf("ordinary DATA failed after rejection: %v", err)
	}
	expectSMTPConnection(t, observed)
	if storage.CountTotal() != 2 {
		t.Fatal("SMTP DATA accepted an unexpected number of messages")
	}
	_ = client.Quit()
}

func TestSMTPDeliverySecurityBatchAndQueueFailureRecovery(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_security_batch BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	header := smtpRecipientVariablesHeader() + "X-Mailgun-Require-TLS: yes\r\n"
	recipients := []string{"alice@example.test", "badr@example.test"}
	if _, err := sendSMTPRecipientVariables(t, fixture, header, recipients); err == nil || len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("injected batch failure left a partial capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_security_batch`); err != nil {
		t.Fatal(err)
	}
	if _, err := sendSMTPRecipientVariables(t, fixture, header, recipients); err != nil {
		t.Fatalf("batch did not recover: %v", err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatal("recovered batch did not create both captures")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.DeliverySecurity == nil || message.DeliverySecurity.RequireTLS == nil || !*message.DeliverySecurity.RequireTLS {
			t.Fatal("recovered capture lost the security request")
		}
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_security_queue BEFORE INSERT ON scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	if id, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\nX-Mailgun-DKIM: no\r\n"); err == nil || id != "" {
		t.Fatal("injected queue failure was accepted")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 0 {
		t.Fatal("queue failure left pending work")
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 2 {
		t.Fatal("queue failure changed captured batch")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_security_queue`); err != nil {
		t.Fatal(err)
	}
	if id, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\nX-Mailgun-DKIM: no\r\n"); err != nil || id == "" {
		t.Fatalf("queue did not recover: %v", err)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 1 {
		t.Fatal("recovered queue did not retain the job")
	}
}

func TestSMTPDeliverySecurityPersonalizedAmbiguityIsPerRecipient(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	variables := "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\",\"id\":1,\"tls\":\"yes\"},\r\n" +
		" \"badr@example.test\":{\"name\":\"Badr\",\"id\":2,\"tls\":\"unsupported\"}}\r\n"
	if _, err := sendSMTPRecipientVariables(t, fixture, variables+"X-Mailgun-Require-TLS: %recipient.tls%\r\n", []string{"alice@example.test", "badr@example.test"}); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("personalized captures=%d", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("recipient capture missing")
		}
		if message.To[0].Address == "alice@example.test" {
			if message.DeliverySecurityUnavailable || message.DeliverySecurity == nil || message.DeliverySecurity.RequireTLS == nil || !*message.DeliverySecurity.RequireTLS {
				t.Fatal("valid recipient setting was lost")
			}
		} else if !message.DeliverySecurityUnavailable || message.DeliverySecurity != nil {
			t.Fatal("unsupported recipient setting was not marked unavailable")
		}
	}
}

func TestSMTPDeliverySecurityScheduledPersonalizedRestart(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	due := time.Now().Add(6 * time.Second).UTC().Truncate(time.Second)
	variables := "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\",\"id\":1,\"tls\":\"yes\"},\r\n" +
		" \"badr@example.test\":{\"name\":\"Badr\",\"id\":2,\"tls\":\"unsupported\"}}\r\n"
	header := variables + "X-Mailgun-Require-TLS: %recipient.tls%\r\nX-Mailgun-Deliver-By: " + due.Format(time.RFC1123Z) + "\r\n"
	if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"}); err != nil {
		t.Fatal(err)
	}
	header = smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "two@example.test"}, "send_at": due.Unix()}) + "X-Mailgun-DKIM: no\r\n"
	if _, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
		t.Fatal(err)
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("scheduled personalized capture appeared before due")
	}
	queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
	if err != nil || len(queued) != 2 {
		t.Fatalf("personalized jobs were not queued: %v", err)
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
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(15 * time.Second)
	for {
		items := smtpAPIMessages(t, fixture.environment)
		if len(items) == 4 {
			seen := map[string]bool{}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("scheduled personalized capture was not readable")
				}
				address := message.To[0].Address
				switch address {
				case "alice@example.test":
					if message.DeliverySecurity == nil || message.DeliverySecurity.RequireTLS == nil || !*message.DeliverySecurity.RequireTLS || message.DeliverySecurityUnavailable {
						t.Fatal("valid personalized declaration was lost")
					}
				case "badr@example.test":
					if message.DeliverySecurity != nil || !message.DeliverySecurityUnavailable {
						t.Fatal("personalized ambiguity was lost")
					}
				case "one@example.test", "two@example.test":
					if message.DeliverySecurity == nil || message.DeliverySecurity.DKIM == nil || *message.DeliverySecurity.DKIM || message.DeliverySecurityUnavailable {
						t.Fatal("SMTP API declaration was lost")
					}
				default:
					t.Fatal("unexpected scheduled recipient")
				}
				seen[address] = true
			}
			if len(seen) != 4 {
				t.Fatal("scheduled recipient captures were duplicated")
			}
			break
		}
		if time.Now().After(deadline) {
			pending, queueErr := storage.ListScheduledEmails(context.Background(), fixture.environment)
			attempts := 0
			for _, entry := range pending {
				attempts += entry.Attempts
			}
			var itemCount int
			var minimumDue int64
			dueErr := db.QueryRow(`SELECT COUNT(*), MIN(CAST(json_extract(value, '$.due') AS INTEGER)) FROM scheduled_emails, json_each(scheduled_emails.Payload, '$.smtp_timed.items')`).Scan(&itemCount, &minimumDue)
			t.Fatalf("scheduled personalized releases=%d pending=%d attempts=%d timed_items=%d per_item_due_in_future=%t queue_error=%v due_error=%v", len(items), len(pending), attempts, itemCount, minimumDue > time.Now().UnixMilli(), queueErr, dueErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(smtpAPIMessages(t, fixture.other)) != 0 {
		t.Fatal("scheduled personalized captures crossed environments")
	}
}
