package storage

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

// Run only against the disposable loopback rqlite node.
func TestRqliteScheduledUniqueCancellation(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMTP_SCHEDULE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace, config.MaxMessages = false, false, 0
	setup("smtp_unique_rqlite")
	defer Close()
	if _, err := db.Exec(`DELETE FROM ` + tenant("scheduled_emails")); err != nil {
		t.Fatal(err)
	}
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nMessage-ID: <unique-race@example.test>\r\nSubject: Synthetic\r\n\r\nBody")}
	if id, err := StoreStandaloneEmailCapture(capture, nil); err != nil || id == "" {
		t.Fatal("existing-message fixture could not be captured")
	}
	due := time.Now().Add(time.Hour)
	item, err := QueueStandaloneUniqueEmailCapture(context.Background(), capture, nil, due)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate cancellation after the duplicate guard failed but before its
	// conditional cleanup delete returns to the worker.
	trigger := fmt.Sprintf(`CREATE TRIGGER cancel_unique_race BEFORE DELETE ON %s WHEN OLD.ID = '%s' BEGIN DELETE FROM %s WHERE ID = OLD.ID; SELECT RAISE(IGNORE); END`, tenant("scheduled_emails"), item.ID, tenant("scheduled_emails"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS cancel_unique_race`)
	if err := processScheduledEmails(context.Background(), due); err != nil {
		t.Fatalf("cancellation was reported as a processing failure: %v", err)
	}
	if queued, err := ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 0 || CountTotal() != 1 {
		t.Fatal("canceled duplicate was not removed cleanly")
	}
}
