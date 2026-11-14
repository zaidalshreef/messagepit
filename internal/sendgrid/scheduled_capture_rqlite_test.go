package sendgrid

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

// Run only against the disposable loopback rqlite node.
func TestRqliteScheduledJSONAtomicityAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SCHEDULE_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression, oldLogging, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression, oldLogging, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression = target.String(), config.DBTenantID("sendgrid_schedule_rqlite"), false, false, 0, 1
	setup()
	defer storage.Close()
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue := config.TenantID + "scheduled_emails"
	if _, err := db.Exec(`DELETE FROM ` + queue); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_json_schedule_second BEFORE INSERT ON %s WHEN (SELECT COUNT(*) FROM %s) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, queue, queue)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS fail_json_schedule_second`)
	if response := makeRequest(t, scheduledJSONBody(t, time.Now()), ""); response.Code != http.StatusInternalServerError {
		t.Fatalf("rqlite second-queue failure returned %d", response.Code)
	}
	if storage.CountTotal() != 0 {
		t.Fatal("rqlite failure left an immediate partial capture")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 0 {
		t.Fatal("rqlite failure left a scheduled group")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_json_schedule_second`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < storage.MaxScheduledEmails-1; i++ {
		query := `INSERT INTO ` + queue + ` (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES (?, '', ?, ?, '', '', 1, '{}', 2)`
		if _, err := db.Exec(query, fmt.Sprintf("limit-%03d", i), time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if response := makeRequest(t, scheduledJSONBody(t, time.Now()), ""); response.Code != http.StatusTooManyRequests {
		t.Fatalf("rqlite queue limit returned %d", response.Code)
	}
	if storage.CountTotal() != 0 {
		t.Fatal("full rqlite queue left an immediate capture")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != storage.MaxScheduledEmails-1 {
		t.Fatal("full rqlite queue left a partial scheduled group")
	}
	if _, err := db.Exec(`DELETE FROM ` + queue); err != nil {
		t.Fatal(err)
	}
	query := `INSERT INTO ` + queue + ` (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES ('size-limit', '', ?, ?, '', '', 1, '{}', ?)`
	if _, err := db.Exec(query, time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli(), storage.MaxScheduledEmailBytes-10); err != nil {
		t.Fatal(err)
	}
	if response := makeRequest(t, scheduledJSONBody(t, time.Now()), ""); response.Code != http.StatusTooManyRequests {
		t.Fatalf("rqlite queue byte limit returned %d", response.Code)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 1 || storage.CountTotal() != 0 {
		t.Fatal("rqlite queue byte limit left partial work")
	}
	if _, err := db.Exec(`DELETE FROM ` + queue); err != nil {
		t.Fatal(err)
	}
	if response := makeRequest(t, scheduledJSONBody(t, time.Now()), ""); response.Code != http.StatusAccepted {
		t.Fatalf("rqlite schedule did not recover: %d", response.Code)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), "")
	if err != nil || len(queued) != 2 || storage.CountTotal() != 1 {
		t.Fatal("rqlite mixed request did not survive restart")
	}
	if err := storage.CancelScheduledEmail(context.Background(), "", queued[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+queue+` SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), queued[0].ID); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for storage.CountTotal() != 3 {
		if time.Now().After(deadline) {
			t.Fatal("rqlite scheduled batch did not release")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if remaining, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(remaining) != 0 {
		t.Fatal("released or canceled rqlite groups remain queued")
	}
}
