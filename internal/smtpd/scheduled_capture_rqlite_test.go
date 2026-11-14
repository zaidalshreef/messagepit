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

// Run only against the disposable loopback rqlite node.
func TestRqliteSMTPScheduledCaptureAndDeduplication(t *testing.T) {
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
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.IgnoreDuplicateIDs = target.String(), config.DBTenantID("smtp_schedule_rqlite"), false, false, 0, 0, true, true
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
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	send := func(messageID string) {
		t.Helper()
		body := fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Scheduled rqlite\r\nMessage-ID: <%s>\r\nX-Mailgun-Deliver-By: %s\r\nX-PM-Tag: rqlite-scheduled\r\nX-PM-Metadata-Scenario: rqlite-fixture\r\n\r\nSynthetic body\r\n", messageID, due)
		if id, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test", "blind@example.test"}, []byte(body), nil, "", nil); err != nil || id == "" {
			t.Fatalf("rqlite scheduled SMTP submission failed: %v", err)
		}
	}
	send("duplicate@example.test")
	send("duplicate@example.test")
	send("recovery@example.test")
	storage.Close()
	config.IgnoreDuplicateIDs = false
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 3 {
		t.Fatal("rqlite scheduled SMTP queue did not survive restart")
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER smtp_schedule_failure BEFORE INSERT ON %smailbox_data BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, config.TenantID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS smtp_schedule_failure`)
	if _, err := db.Exec(`UPDATE `+queue+` SET Due = ?`, time.Now().Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil || len(queued) != 3 {
			t.Fatalf("rqlite failure changed scheduled queue: %v", err)
		}
		if queued[0].Attempts > 0 && queued[1].Attempts > 0 && queued[2].Attempts > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rqlite injected failure was not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if storage.CountTotal() != 0 {
		t.Fatal("rqlite failure left a partial SMTP capture")
	}
	if _, err := db.Exec(`DROP TRIGGER smtp_schedule_failure`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE ` + queue + ` SET RetryAfter = 0`); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(queued) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rqlite scheduled SMTP queue did not recover")
		}
		time.Sleep(50 * time.Millisecond)
	}
	items, err := storage.List(0, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("rqlite duplicate suppression or recovery captured %d messages: %v", len(items), err)
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.CaptureMetadata["scenario"] != "rqlite-fixture" || len(message.Tags) != 1 || message.Tags[0] != "rqlite-scheduled" {
			t.Fatal("rqlite scheduled SMTP lost metadata or tags")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || !strings.Contains(strings.ToLower(string(raw)), "x-mailgun-deliver-by:") {
			t.Fatal("rqlite scheduled SMTP lost its original header")
		}
	}
}
