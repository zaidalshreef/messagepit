package smtpd

import (
	"context"
	"database/sql"
	"fmt"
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

func TestRqliteSMTPRecipientVariablesRecovery(t *testing.T) {
	testRqliteSMTPRecipientRecovery(t, false)
}

func TestRqliteSMTPRecipientContainerRecovery(t *testing.T) {
	testRqliteSMTPRecipientRecovery(t, true)
}

func testRqliteSMTPRecipientRecovery(t *testing.T, container bool) {
	t.Helper()
	if os.Getenv("MIM_DEVLAB_RQLITE_SMTP_SCHEDULE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression, oldLogging, oldIgnore := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.IgnoreDuplicateIDs
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.IgnoreDuplicateIDs = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression, oldLogging, oldIgnore
	})
	tenant := "smtp_recipient_variables_rqlite"
	if container {
		tenant = "smtp_recipient_container_rqlite"
	}
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.IgnoreDuplicateIDs = target.String(), config.DBTenantID(tenant), false, false, 0, 1, true, true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if err := storage.DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue := config.TenantID + "scheduled_emails"
	if _, err := db.Exec(`DELETE FROM ` + queue); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(8 * time.Second).UTC().Format(time.RFC1123Z)
	header := smtpRecipientVariablesHeader() + "X-Mailgun-Variables: {\"personal\":\"%recipient.name%\"}\r\n" + "X-Mailgun-Deliver-By: " + due + "\r\n"
	envelope := []string{"alice@example.test", "badr@example.test"}
	send := func() (string, error) {
		if !container {
			return sendSMTPRecipientVariables(t, smtpScheduleFixture{}, header, envelope)
		}
		variables := `{"alice@example.test":{"name":"Alice"},"badr@example.test":{"name":"بدر"}}`
		raw := smtpVariableContainerWithMessage("", variables, string(smtpRecipientVariableMessage(header)))
		return saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, raw, nil, "", nil)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER reject_smtp_recipient_variable_queue BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, queue)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS reject_smtp_recipient_variable_queue`)
	if _, err := send(); err == nil || storage.CountTotal() != 0 {
		t.Fatal("rqlite queue failure left a personalized capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_smtp_recipient_variable_queue`); err != nil {
		t.Fatal(err)
	}
	if id, err := send(); err != nil || id == "" || storage.CountTotal() != 0 {
		t.Fatalf("rqlite personalized queue submission failed: %v", err)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER reject_smtp_recipient_variable_release BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, config.TenantID+"mailbox_data")
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS reject_smtp_recipient_variable_release`)
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(18 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil || len(queued) != 1 || queued[0].Count != 2 {
			t.Fatal("rqlite release failure lost queued recipients")
		}
		if queued[0].Attempts > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rqlite release failure was not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if storage.CountTotal() != 0 {
		t.Fatal("rqlite release failure left a partial batch")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_smtp_recipient_variable_release`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE ` + queue + ` SET RetryAfter = 0`); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(12 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(queued) == 0 && storage.CountTotal() == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rqlite recipient-variable queue did not recover")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, item := range smtpAPIMessages(t, "") {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
			t.Fatal("rqlite recipient capture lost data")
		}
		name, other := "Alice", "badr@example.test"
		if message.To[0].Address == "badr@example.test" {
			name, other = "بدر", "alice@example.test"
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || message.CaptureMetadataUnavailable || message.CaptureMetadata["personal"] != name ||
			!strings.Contains(message.Text, "Hello "+name) || strings.Contains(string(raw), other) ||
			strings.Contains(strings.ToLower(string(raw)), "x-mailgun-recipient-variables") || strings.Contains(string(raw), "privateunused") {
			t.Fatal("rqlite recipient capture was incorrect or leaked private variables")
		}
	}
}
