package smtpd

import (
	"context"
	"database/sql"
	"fmt"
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
func TestRqliteSMTPAPISubstitutionRecovery(t *testing.T) {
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
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.IgnoreDuplicateIDs = target.String(), config.DBTenantID("smtp_substitution_rqlite"), false, false, 0, 1, true, true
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
	header := smtpAPIHeader(t, map[string]any{
		"to": []string{"alice@example.test", "badr@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}},
		"send_each_at": []int64{0, time.Now().Add(8 * time.Second).Unix()}, "unique_args": map[string]string{"client": "rqlitemeta-name-"},
	})
	trigger := fmt.Sprintf(`CREATE TRIGGER reject_smtp_substitution_queue BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, queue)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS reject_smtp_substitution_queue`)
	if _, err := smtpSubstitutionMessage(t, smtpScheduleFixture{}, []string{"placeholder@example.test"}, header); err == nil || storage.CountTotal() != 0 {
		t.Fatal("rqlite queue failure left an immediate personalized capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_smtp_substitution_queue`); err != nil {
		t.Fatal(err)
	}
	if id, err := smtpSubstitutionMessage(t, smtpScheduleFixture{}, []string{"placeholder@example.test"}, header); err != nil || id == "" || storage.CountTotal() != 1 {
		t.Fatalf("rqlite mixed personalized submission failed: %v", err)
	}
	storage.Close()
	config.IgnoreDuplicateIDs = false
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER reject_smtp_substitution_release BEFORE INSERT ON %s WHEN (SELECT COUNT(*) FROM %s) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, config.TenantID+"mailbox_data", config.TenantID+"mailbox_data")
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS reject_smtp_substitution_release`)
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(18 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil || len(queued) != 1 {
			t.Fatal("rqlite release failure lost the scheduled personalized recipient")
		}
		if queued[0].Attempts > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rqlite release failure was not observed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if storage.CountTotal() != 1 {
		t.Fatal("rqlite release failure left a partial capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_smtp_substitution_release`); err != nil {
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
			t.Fatal("rqlite personalized queue did not recover")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, item := range smtpAPIMessages(t, "") {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
			t.Fatal("rqlite personalized message lost data")
		}
		name, other := "Alice", "badr@example.test"
		if message.To[0].Address == "badr@example.test" {
			name, other = "Badr", "alice@example.test"
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || !strings.Contains(message.Text, "Hello "+name) || strings.Contains(string(raw), other) || strings.Contains(string(raw), `"sub"`) {
			t.Fatal("rqlite personalized message was incorrect or leaked recipient routing")
		}
		if message.CaptureMetadataUnavailable || message.CaptureMetadata["client"] != "rqlitemeta"+name {
			t.Fatal("rqlite recipient metadata did not recover with the capture")
		}
		found, _, err := storage.Search("rqlitemeta"+name, "", 0, 0, 10)
		if err != nil || len(found) != 1 || found[0].ID != item.ID {
			t.Fatal("rqlite recovered recipient metadata was not searchable")
		}
	}
}
