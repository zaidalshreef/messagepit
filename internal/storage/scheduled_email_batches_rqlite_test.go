package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

// Run only against the disposable loopback rqlite node.
func TestRqliteScheduledEmailBatchLifecycle(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_EMAIL_BATCH_TEST") != "1" {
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
	setup("email_batch_rqlite")
	defer Close()
	ctx := context.Background()
	if err := DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"scheduled_emails", "scheduled_email_batches"} {
		if _, err := db.Exec(`DELETE FROM ` + tenant(table)); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := CreateScheduledEmailBatch(ctx, "", "")
	if err != nil || batch.ID == "" {
		t.Fatalf("issue batch: %v", err)
	}
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	inputs := []TimedEmailCapture{{Capture: scheduledFixtureCapture()[0]}, {Capture: scheduledFixtureCapture()[0], Due: due}}
	if err := StoreTimedEmailCapturesInBatch(ctx, "", "", "missing-id", inputs, nil, false); !errors.Is(err, ErrScheduledEmailBatchNotFound) {
		t.Fatalf("invalid batch did not reject mixed work: %v", err)
	}
	if CountTotal() != 0 {
		t.Fatal("invalid batch left an immediate capture")
	}
	if err := StoreTimedEmailCapturesInBatch(ctx, "", "", batch.ID, inputs, nil, false); err != nil || CountTotal() != 1 {
		t.Fatalf("mixed batch failed: %v", err)
	}
	list, err := ListScheduledEmails(ctx, "")
	if err != nil || len(list) != 1 || list[0].BatchID != batch.ID {
		t.Fatalf("batch queue missing: %#v, %v", list, err)
	}
	var encoded string
	if err := db.QueryRow(`SELECT Payload FROM `+tenant("scheduled_emails")+` WHERE ID = ?`, list[0].ID).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var old struct {
		Captures []EmailCapture `json:"captures"`
	}
	if json.Unmarshal([]byte(encoded), &old) != nil || len(old.Captures) != 0 {
		t.Fatal("old worker could release controlled work")
	}
	if err := CreateScheduledEmailBatchControl(ctx, "", "", batch.ID, "pause"); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if err := StoreTimedEmailCapturesInBatch(ctx, "", "", batch.ID, inputs, nil, false); !errors.Is(err, ErrScheduledEmailBatchConflict) || CountTotal() != 1 {
		t.Fatalf("paused mixed request was not atomic: %v", err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err != nil || CountTotal() != 1 {
		t.Fatalf("paused work released after restart: %v", err)
	}
	if err := DeleteScheduledEmailBatchControl(ctx, "", "", batch.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if err := processScheduledEmails(ctx, due.Add(time.Second)); err != nil || CountTotal() != 2 {
		t.Fatalf("resumed work did not release: %v", err)
	}
	if list, err := ListScheduledEmails(ctx, ""); err != nil || len(list) != 0 {
		t.Fatal("released work remained queued")
	}
	other, err := CreateScheduledEmailBatch(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := StoreTimedEmailCapturesInBatch(ctx, "", "", other.ID, batchTimedCapture(due), nil, false); err != nil {
		t.Fatal(err)
	}
	if err := CreateScheduledEmailBatchControl(ctx, "", "", other.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err != nil || CountTotal() != 2 {
		t.Fatalf("cancelled work released: %v", err)
	}
	// Competing stale controls must not both succeed.
	race, err := CreateScheduledEmailBatch(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, status := range []string{"pause", "cancel"} {
		workers.Add(1)
		go func(status string) {
			defer workers.Done()
			<-start
			results <- CompareAndSetScheduledEmailBatchControl(ctx, "", "", race.ID, "", status)
		}(status)
	}
	close(start)
	workers.Wait()
	close(results)
	passed, conflicts := 0, 0
	for err := range results {
		if err == nil {
			passed++
		} else if errors.Is(err, ErrScheduledEmailBatchConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || conflicts != 1 {
		t.Fatalf("rqlite CAS race: %d success, %d conflicts", passed, conflicts)
	}
	// A rejected migration marker must roll back the table, column and index.
	for _, statement := range []string{
		`DROP INDEX ` + tenant("idx_scheduled_email_batch"),
		`ALTER TABLE ` + tenant("scheduled_emails") + ` DROP COLUMN BatchID`,
		`DROP TABLE ` + tenant("scheduled_email_batches"),
		`DELETE FROM ` + tenant("schemas") + ` WHERE Version = '4.39.0'`,
		fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s WHEN NEW.Version='4.39.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("reject_batch_marker"), tenant("schemas")),
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted rejected marker")
	}
	var columns, tables, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name='BatchID'`, tenant("scheduled_emails")).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tenant("scheduled_email_batches")).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("schemas") + ` WHERE Version='4.39.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || tables != 0 || markers != 0 {
		t.Fatal("failed migration left schema changes or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER ` + tenant("reject_batch_marker")); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil || CountTotal() != 2 {
		t.Fatalf("migration retry or message preservation failed: %v", err)
	}
}
