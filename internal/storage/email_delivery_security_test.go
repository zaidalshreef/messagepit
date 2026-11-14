package storage

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailDeliverySecurityRoundTripAndReindex(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "security.db"))
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("security")
	defer Close()
	yes, no := true, false
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	capture := EmailCapture{Body: body, DeliverySecurity: &EmailDeliverySecurity{RequireTLS: &yes, SkipTLSVerification: &no, DKIM: &yes}}
	if EmailCaptureWeight(capture) <= len(body) || EmailCaptureWeight(EmailCapture{Body: body, DeliverySecurityUnavailable: true}) <= len(body) {
		t.Fatal("security metadata was not included in capture weight")
	}
	id, err := StoreStandaloneEmailCapture(capture, nil)
	if err != nil {
		t.Fatal(err)
	}
	legacyID, err := StoreStandaloneEmailCapture(EmailCapture{Body: body}, nil)
	if err != nil {
		t.Fatal(err)
	}
	unavailableID, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, DeliverySecurityUnavailable: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		message, err := ReadMessage(id)
		if err != nil || message.DeliverySecurityUnavailable || message.DeliverySecurity == nil || message.DeliverySecurity.RequireTLS == nil || !*message.DeliverySecurity.RequireTLS || message.DeliverySecurity.SkipTLSVerification == nil || *message.DeliverySecurity.SkipTLSVerification || message.DeliverySecurity.DKIM == nil || !*message.DeliverySecurity.DKIM {
			t.Fatalf("security round-trip failed: %v", err)
		}
		legacy, err := ReadMessage(legacyID)
		if err != nil || legacy.DeliverySecurity != nil || legacy.DeliverySecurityUnavailable {
			t.Fatal("legacy capture gained security defaults")
		}
		unavailable, err := ReadMessage(unavailableID)
		if err != nil || unavailable.DeliverySecurity != nil || !unavailable.DeliverySecurityUnavailable {
			t.Fatal("unavailable state was lost")
		}
	}
	check()
	ReindexAll()
	check()
	before := CountTotal()
	for _, invalid := range []EmailCapture{
		{Body: body, DeliverySecurity: &EmailDeliverySecurity{}},
		{Body: body, DeliverySecurity: &EmailDeliverySecurity{DKIM: &yes}, DeliverySecurityUnavailable: true},
	} {
		if _, err := StoreStandaloneEmailCapture(invalid, nil); err == nil {
			t.Fatal("invalid metadata was accepted")
		}
	}
	if CountTotal() != before {
		t.Fatal("invalid metadata produced a capture")
	}
	var original string
	query := fmt.Sprintf(`SELECT Metadata FROM %s WHERE ID=?`, tenant("mailbox"))
	if err := db.QueryRow(query, id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	update := fmt.Sprintf(`UPDATE %s SET Metadata=? WHERE ID=?`, tenant("mailbox"))
	for _, malformed := range []string{
		`{"DeliverySecurity":{}}`,
		`{"DeliverySecurity":{"require_tls":"yes"}}`,
		`{"DeliverySecurity":{"require_tls":true,"extra":false}}`,
		`{"DeliverySecurity":{"require_tls":true,"require_tls":false}}`,
		`{"DeliverySecurity":{"dkim":true},"deliverysecurity":{"dkim":false}}`,
		`{"DeliverySecurityUnavailable":true,"deliverysecurityunavailable":false}`,
		`{"DeliverySecurity":{"dkim":true},"DeliverySecurityUnavailable":true}`,
	} {
		if _, err := db.Exec(update, malformed, id); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadMessage(id); !errors.Is(err, ErrUnreadableCapture) {
			t.Fatalf("invalid metadata was exposed: %v", err)
		}
		ReindexAll()
		var retained string
		if err := db.QueryRow(query, id).Scan(&retained); err != nil || retained != malformed {
			t.Fatal("reindex overwrote unreadable metadata")
		}
	}
	if _, err := db.Exec(update, original, id); err != nil {
		t.Fatal(err)
	}
	check()
}
