package smtpd

import (
	"context"
	"database/sql"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRqliteSMTPDeliverySecurityRestartAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMTP_SECURITY_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use an isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging, oldIgnore := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.IgnoreDuplicateIDs
	oldRelay, oldMatching, oldForward := config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.IgnoreDuplicateIDs = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging, oldIgnore
		config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = oldRelay, oldMatching, oldForward
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.IgnoreDuplicateIDs = target.String(), config.DBTenantID("smtp_security_rqlite"), false, false, 0, true, false
	config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = false, nil, config.SMTPForwardConfigStruct{}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	send := func(headers string) (string, error) {
		body := "From: sender@example.test\r\nTo: recipient@example.test\r\n" + headers + "\r\nSynthetic body\r\n"
		return saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, []byte(body), nil, "", nil)
	}
	id, err := send("X-Mailgun-Require-TLS: yes\r\n")
	if err != nil || id == "" {
		t.Fatalf("standalone capture failed: %v", err)
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_smtp_security_rqlite BEFORE INSERT ON smtp_security_rqlite_scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	headers := "X-Mailgun-Deliver-By: " + due + "\r\nX-Mailgun-DKIM: yes\r\nX-Mailgun-DKIM: no\r\n"
	if _, err := send(headers); err == nil {
		t.Fatal("queue failure was accepted")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 0 {
		t.Fatal("queue failure left scheduled work")
	}
	if storage.CountTotal() != 1 {
		t.Fatal("queue failure changed existing captures")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_smtp_security_rqlite`); err != nil {
		t.Fatal(err)
	}
	if id, err := send(headers); err != nil || id == "" {
		t.Fatalf("queue did not recover: %v", err)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatalf("database reopen failed: %v", err)
	}
	if _, err := db.Exec(`UPDATE smtp_security_rqlite_scheduled_emails SET Due = ?`, time.Now().Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for {
		items := smtpAPIMessages(t, "")
		if len(items) == 2 {
			var valid, unavailable bool
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(raw), "X-Mailgun-Require-TLS: yes") {
					valid = message.DeliverySecurity != nil && message.DeliverySecurity.RequireTLS != nil && *message.DeliverySecurity.RequireTLS && !message.DeliverySecurityUnavailable
				}
				if strings.Contains(string(raw), "X-Mailgun-DKIM: yes") {
					unavailable = message.DeliverySecurityUnavailable && message.DeliverySecurity == nil
				}
			}
			if !valid || !unavailable {
				t.Fatal("rqlite capture lost security declaration or ambiguity")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled rqlite capture did not recover")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
