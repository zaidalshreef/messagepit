package storage

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestDeleteMessagesHandlesMissingAndDuplicateIDs(t *testing.T) {
	setup("bulk_delete_missing")
	defer Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
	first, err := Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	if err := DeleteMessages([]string{first, "missing-id", first, second}); err != nil {
		t.Fatalf("bulk deletion with missing or duplicate IDs: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var remaining int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID IN (?, ?)`, tenant("mailbox"))
	if err := db.QueryRowContext(ctx, query, first, second).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("valid records remain or database is unavailable: count=%d error=%v", remaining, err)
	}
	if got := DeletedCount(); got != before+2 {
		t.Fatalf("deleted email count: before=%d after=%d", before, got)
	}
}

func assertDeletionRollsBackAndReleasesDatabase(t *testing.T, tenantID string, deleteEmail func(string) error) {
	t.Helper()
	setup(tenantID)
	defer Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic\r\n")
	id, err := Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_bulk_data BEFORE DELETE ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("mailbox_data"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	if err := deleteEmail(id); err == nil {
		t.Fatal("bulk deletion succeeded despite an injected failure")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var remaining int
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox")), id).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("failed deletion did not roll back or release the database: count=%d error=%v", remaining, err)
	}
	if got := DeletedCount(); got != before {
		t.Fatalf("rolled-back deletion was counted: before=%d after=%d", before, got)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_bulk_data`); err != nil {
		t.Fatal(err)
	}
	if err := deleteEmail(id); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	if got := DeletedCount(); got != before+1 {
		t.Fatalf("committed deletion count: before=%d after=%d", before, got)
	}
}

func TestDeleteMessagesRollsBackAndReleasesDatabaseOnFailure(t *testing.T) {
	assertDeletionRollsBackAndReleasesDatabase(t, "bulk_delete_rollback", func(id string) error {
		return DeleteMessages([]string{id})
	})
}

func TestDeleteAllRollsBackAndReleasesDatabaseOnFailure(t *testing.T) {
	assertDeletionRollsBackAndReleasesDatabase(t, "delete_all_rollback", func(string) error {
		return DeleteAllMessages()
	})
}

func TestDeleteSearchRollsBackAndReleasesDatabaseOnFailure(t *testing.T) {
	assertDeletionRollsBackAndReleasesDatabase(t, "delete_search_rollback", func(string) error {
		return DeleteSearch("subject:Synthetic", "UTC")
	})
}

func assertConcurrentDeletesCountEachEmailOnce(t *testing.T, tenantID string, deleteEmail func(string) error) {
	t.Helper()
	setup(tenantID)
	defer Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic\r\n")
	id, err := Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Queue both callers behind the sole database connection before allowing
	// either to select the record. This exercises the selection/deletion gap.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connection, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	waitsBefore := db.Stats().WaitCount
	before := DeletedCount()
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- deleteEmail(id) }()
	}
	for db.Stats().WaitCount < waitsBefore+2 {
		select {
		case <-ctx.Done():
			t.Fatal("both delete requests did not reach the database")
		case <-time.After(time.Millisecond):
		}
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case err := <-results:
			if err != nil {
				t.Errorf("concurrent deletion: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("concurrent deletions did not finish")
		}
	}
	if got := DeletedCount(); got != before+1 {
		t.Fatalf("one email was counted more than once: before=%d after=%d", before, got)
	}
	if got := CountTotal(); got != 0 {
		t.Fatalf("deleted email remains: count=%d", got)
	}
}

func TestConcurrentBulkDeletesCountEachEmailOnce(t *testing.T) {
	assertConcurrentDeletesCountEachEmailOnce(t, "bulk_delete_concurrent", func(id string) error {
		return DeleteMessages([]string{id})
	})
}

func TestConcurrentDeleteAllCountsEachEmailOnce(t *testing.T) {
	assertConcurrentDeletesCountEachEmailOnce(t, "delete_all_concurrent", func(string) error {
		return DeleteAllMessages()
	})
}

func TestConcurrentSearchDeletesCountEachEmailOnce(t *testing.T) {
	assertConcurrentDeletesCountEachEmailOnce(t, "delete_search_concurrent", func(string) error {
		return DeleteSearch("subject:Synthetic", "UTC")
	})
}

func TestDeleteSearchRejectsMalformedRowWithoutPartialDeletion(t *testing.T) {
	setup("delete_search_bad_row")
	defer Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic\r\n")
	badID, err := Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Store(&message, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Size = ? WHERE ID = ?`, tenant("mailbox")), "not-a-number", badID); err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	if err := DeleteSearch("subject:Synthetic", "UTC"); err == nil {
		t.Error("malformed matching row was silently ignored")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var remaining int
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant("mailbox"))).Scan(&remaining); err != nil || remaining != 2 {
		t.Errorf("search deletion changed messages or retained the connection: remaining=%d error=%v", remaining, err)
	}
	if got := DeletedCount(); got != before {
		t.Errorf("failed search deletion changed the counter: before=%d after=%d", before, got)
	}
}
