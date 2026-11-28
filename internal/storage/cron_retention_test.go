package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func retentionFixture(t *testing.T, tenantID string) (string, string) {
	t.Helper()
	oldDB, oldTenant := config.Database, config.TenantID
	oldMax, oldAge, oldDemo := config.MaxMessages, config.MaxAgeInHours, config.DemoMode
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	setup(tenantID)
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID = oldDB, oldTenant
		config.MaxMessages, config.MaxAgeInHours, config.DemoMode = oldMax, oldAge, oldDemo
		config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen
	})
	config.MaxMessages, config.MaxAgeInHours, config.DemoMode = 1, 0, false
	config.LocalAuth, config.OpenWorkspace = false, false
	oldID, err := Store(&testTextEmail, nil)
	if err != nil {
		t.Fatal(err)
	}
	freshID, err := Store(&testTextEmail, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{oldID, freshID} {
		if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Created = ? WHERE ID = ?`, tenant("mailbox")), i+1, id); err != nil {
			t.Fatal(err)
		}
	}
	return oldID, freshID
}

func assertRetentionRows(t *testing.T, oldID, freshID string, oldExists bool) {
	t.Helper()
	for _, item := range []struct {
		id     string
		exists bool
	}{{oldID, oldExists}, {freshID, true}} {
		for _, table := range []string{"mailbox", "mailbox_data"} {
			var count int
			err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant(table)), item.id).Scan(&count)
			if err != nil || (count == 1) != item.exists {
				t.Errorf("%s for retained message: count=%d, want exists=%v, error=%v", table, count, item.exists, err)
			}
		}
	}
}

func TestAutomaticPruneRollsBackOnDeleteFailure(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_failure")
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_auto_prune BEFORE DELETE ON %s BEGIN SELECT RAISE(ABORT, 'synthetic deletion failure'); END`, tenant("mailbox"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.Exec(`DROP TRIGGER IF EXISTS fail_auto_prune`) }()
	beforeCount, beforeSize := DeletedCount(), getDeletedSize()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, true)
	if got := DeletedCount(); got != beforeCount {
		t.Errorf("failed prune counted deletions: got %d, want %d", got, beforeCount)
	}
	if got := getDeletedSize(); got != beforeSize {
		t.Errorf("failed prune counted deleted bytes: got %d, want %d", got, beforeSize)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_auto_prune`); err != nil {
		t.Fatal(err)
	}
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, false)
	if got := DeletedCount(); got != beforeCount+1 {
		t.Errorf("successful retry deletion count: got %d, want %d", got, beforeCount+1)
	}
	if got := getDeletedSize(); got != beforeSize+uint64(len(testTextEmail)) {
		t.Errorf("successful retry deleted bytes: got %d, want %d", got, beforeSize+uint64(len(testTextEmail)))
	}
}

func TestAutomaticPruneRollsBackOnTagCleanupFailure(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_tag_failure")
	if _, err := db.Exec(fmt.Sprintf(`INSERT INTO %s (Name) VALUES (?)`, tenant("tags")), "synthetic-retention-tag"); err != nil {
		t.Fatal(err)
	}
	var tagID int
	if err := db.QueryRow(fmt.Sprintf(`SELECT ID FROM %s WHERE Name = ?`, tenant("tags")), "synthetic-retention-tag").Scan(&tagID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`INSERT INTO %s (ID, TagID) VALUES (?, ?)`, tenant("message_tags")), oldID, tagID); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_auto_prune_tag BEFORE DELETE ON %s BEGIN SELECT RAISE(ABORT, 'synthetic tag failure'); END`, tenant("tags"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.Exec(`DROP TRIGGER IF EXISTS fail_auto_prune_tag`) }()
	before := DeletedCount()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, true)
	var links int
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("message_tags")), oldID).Scan(&links); err != nil || links != 1 {
		t.Errorf("failed cleanup changed message tags: count=%d, error=%v", links, err)
	}
	if got := DeletedCount(); got != before {
		t.Errorf("failed cleanup counted deletions: got %d, want %d", got, before)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_auto_prune_tag`); err != nil {
		t.Fatal(err)
	}
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, false)
	var tags int
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("tags")), tagID).Scan(&tags); err != nil || tags != 0 {
		t.Errorf("successful retry retained the unused tag: count=%d, error=%v", tags, err)
	}
	if got := DeletedCount(); got != before+1 {
		t.Errorf("successful retry deletion count: got %d, want %d", got, before+1)
	}
}

func TestAutomaticPruneCountsOverlappingAgeAndSizeLimitsOnce(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_overlap")
	config.MaxAgeInHours = 1
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Created = ? WHERE ID = ?`, tenant("mailbox")), time.Now().UnixMilli(), freshID); err != nil {
		t.Fatal(err)
	}
	beforeCount, beforeSize := DeletedCount(), getDeletedSize()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, false)
	if got := DeletedCount(); got != beforeCount+1 {
		t.Errorf("overlapping policies counted %d deletions, want one", got-beforeCount)
	}
	if got := getDeletedSize(); got != beforeSize+uint64(len(testTextEmail)) {
		t.Errorf("overlapping policies counted %d bytes, want %d", got-beforeSize, len(testTextEmail))
	}
}

func TestAutomaticPruneHonorsAgeWithoutCountLimit(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_age_only")
	config.MaxMessages, config.MaxAgeInHours = 0, 1
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Created = ? WHERE ID = ?`, tenant("mailbox")), time.Now().UnixMilli(), freshID); err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, false)
	if got := DeletedCount(); got != before+1 {
		t.Errorf("age-only cleanup counted %d deletions, want one", got-before)
	}
}

func TestAutomaticPruneRejectsMalformedSizeWithoutDeletion(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_bad_size")
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Size = ? WHERE ID = ?`, tenant("mailbox")), "invalid", oldID); err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, true)
	if got := DeletedCount(); got != before {
		t.Errorf("malformed size changed the deletion count: before=%d after=%d", before, got)
	}
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Size = ? WHERE ID = ?`, tenant("mailbox")), len(testTextEmail), oldID); err != nil {
		t.Fatal(err)
	}
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, false)
}

func TestAutomaticPruneWithNoCandidatesPreservesUnusedTags(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_no_candidates")
	config.MaxMessages = 2
	if _, err := db.Exec(fmt.Sprintf(`INSERT INTO %s (Name) VALUES (?)`, tenant("tags")), "synthetic-unused"); err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, true)
	selection, args := automaticEmailSelection(time.Now())
	var deleted []string
	var err error
	if sqlDriver == "rqlite" {
		deleted, _, err = deleteRqliteSelectedMessages(context.Background(), selection, args, 0, pinSkip)
	} else {
		deleted, _, err = deleteSQLiteMessagesMatching(`m.ID IN (`+selection+`)`, args)
	}
	if err != nil || len(deleted) != 0 {
		t.Errorf("empty cleanup returned records or an error: count=%d error=%v", len(deleted), err)
	}
	var tags int
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Name = ?`, tenant("tags")), "synthetic-unused").Scan(&tags); err != nil || tags != 1 {
		t.Errorf("empty cleanup changed unrelated tags: count=%d error=%v", tags, err)
	}
	if got := DeletedCount(); got != before {
		t.Errorf("empty cleanup counted deletions: before=%d after=%d", before, got)
	}
}

func TestAutomaticPruneHonorsDemoOffset(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_demo")
	config.DemoMode = true
	before := DeletedCount()
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, true)
	if got := DeletedCount(); got != before {
		t.Errorf("demo offset counted deletions: before=%d after=%d", before, got)
	}
	config.DemoMode = false
	pruneMessages()
	assertRetentionRows(t, oldID, freshID, false)
}

func TestConcurrentAutomaticPrunesPreserveLimit(t *testing.T) {
	oldID, freshID := retentionFixture(t, "auto_prune_concurrent")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	waits, before := db.Stats().WaitCount, DeletedCount()
	done := make(chan struct{}, 2)
	for range 2 {
		go func() { pruneMessages(); done <- struct{}{} }()
	}
	for db.Stats().WaitCount < waits+2 {
		select {
		case <-ctx.Done():
			t.Fatal("both cleanup calls did not reach the database")
		case <-time.After(time.Millisecond):
		}
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("concurrent cleanup did not finish")
		}
	}
	assertRetentionRows(t, oldID, freshID, false)
	if got := DeletedCount(); got != before+1 {
		t.Errorf("concurrent cleanup deletion count: before=%d after=%d", before, got)
	}
}

func TestAutomaticPruneBatchesLargeMailbox(t *testing.T) {
	oldID, _ := retentionFixture(t, "auto_prune_bounded")
	insert := fmt.Sprintf(`WITH RECURSIVE n(i) AS (VALUES (3) UNION ALL SELECT i+1 FROM n WHERE i < 5002)
		INSERT INTO %s (Created, ID, MessageID, Subject, Metadata, Size, Inline, Attachments, SearchText, Read, Snippet)
		SELECT i, printf('synthetic-%%05d', i), '', 'Synthetic', '{}', 1, 0, 0, '', 0, '' FROM n`, tenant("mailbox"))
	if _, err := db.Exec(insert); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`INSERT INTO %s (ID, Email, Compressed) SELECT ID, 'x', 0 FROM %s WHERE ID LIKE 'synthetic-%%'`, tenant("mailbox_data"), tenant("mailbox"))); err != nil {
		t.Fatal(err)
	}
	before := DeletedCount()
	for run, want := range []int{2, 1} {
		pruneMessages()
		for _, table := range []string{"mailbox", "mailbox_data"} {
			var count int
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&count); err != nil || count != want {
				t.Errorf("cleanup run %d left %s count=%d, want %d, error=%v", run+1, table, count, want, err)
			}
		}
		if run == 0 {
			for _, item := range []struct {
				id   string
				want int
			}{{oldID, 0}, {"synthetic-05001", 1}, {"synthetic-05002", 1}} {
				var count int
				err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox")), item.id).Scan(&count)
				if err != nil || count != item.want {
					t.Errorf("first batch retained the wrong message: count=%d want=%d error=%v", count, item.want, err)
				}
			}
		}
	}
	if got := DeletedCount(); got != before+5001 {
		t.Errorf("bounded cleanup deletion count: before=%d after=%d", before, got)
	}
}

func TestAutomaticPruneBoundsCombinedPolicies(t *testing.T) {
	oldID, _ := retentionFixture(t, "auto_prune_combined_bound")
	insert := fmt.Sprintf(`WITH RECURSIVE n(i) AS (VALUES (3) UNION ALL SELECT i+1 FROM n WHERE i < 10002)
		INSERT INTO %s (Created, ID, MessageID, Subject, Metadata, Size, Inline, Attachments, SearchText, Read, Snippet)
		SELECT 10004-i, printf('synthetic-%%05d', i), '', 'Synthetic', '{}', 1, 0, 0, '', 0, '' FROM n`, tenant("mailbox"))
	if _, err := db.Exec(insert); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`INSERT INTO %s (ID, Email, Compressed) SELECT ID, 'x', 0 FROM %s WHERE ID LIKE 'synthetic-%%'`, tenant("mailbox_data"), tenant("mailbox"))); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Created = ? WHERE ID = ?`, tenant("mailbox")), time.Now().UnixMilli(), "synthetic-00003"); err != nil {
		t.Fatal(err)
	}
	// Exercise disjoint candidates from the age and count policies.
	if _, err := db.Exec(fmt.Sprintf(`DROP INDEX IF EXISTS %s`, tenant("idx_created"))); err != nil {
		t.Fatal(err)
	}
	config.MaxAgeInHours = 1
	before := DeletedCount()
	remaining := 10002
	for run := 0; run < 3 && remaining > 1; run++ {
		previous := remaining
		pruneMessages()
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant("mailbox"))).Scan(&remaining); err != nil {
			t.Fatal(err)
		}
		var bodies, fresh int
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant("mailbox_data"))).Scan(&bodies); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox")), "synthetic-00003").Scan(&fresh); err != nil {
			t.Fatal(err)
		}
		if remaining < 1 || previous-remaining < 1 || previous-remaining > 10000 || bodies != remaining || fresh != 1 {
			t.Errorf("combined cleanup run %d: before=%d after=%d bodies=%d fresh=%d", run+1, previous, remaining, bodies, fresh)
		}
		if run == 0 {
			var oldest int
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox")), oldID).Scan(&oldest); err != nil || oldest != 0 {
				t.Errorf("combined cleanup retained the oldest message: count=%d error=%v", oldest, err)
			}
		}
	}
	if remaining != 1 {
		t.Errorf("combined cleanup left %d messages after three runs, want one", remaining)
	}
	if got := DeletedCount(); got != before+10001 {
		t.Errorf("combined cleanup deletion count: before=%d after=%d", before, got)
	}
}

func TestAutomaticPruneRechecksLegacyOwnership(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "retention-ownership.db"))
	oldID, freshID := retentionFixture(t, "auto_prune_ownership")
	config.LocalAuth = true
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic retention")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Another project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	if _, err := db.Exec(fmt.Sprintf(`INSERT INTO %s (Kind, RecordID, EnvironmentID) VALUES (?, ?, ?)`, tenant("message_ownership")), "email", oldID, envs[0].ID); err != nil {
		t.Fatal(err)
	}
	deleted, _, err := deleteSQLiteMessagesInEnvironment([]string{oldID, freshID}, LegacyEnvironmentID)
	if err != nil || len(deleted) != 1 || deleted[0] != freshID {
		t.Fatalf("legacy deletion did not recheck ownership: deleted=%v error=%v", deleted, err)
	}
	if exists, err := RecordInEnvironment(ctx, "email", oldID, envs[0].ID); err != nil || !exists {
		t.Fatalf("another environment lost its record: exists=%v error=%v", exists, err)
	}
}

func TestAutomaticPruneCommitFailureDoesNotReportSuccess(t *testing.T) {
	for _, mode := range []struct {
		name   string
		shared bool
	}{{"standalone", false}, {"workspace", true}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "retention-commit.db"))
			oldID, freshID := retentionFixture(t, "auto_prune_commit")
			config.LocalAuth = mode.shared
			var updates <-chan struct{}
			if mode.shared {
				var stop func()
				var err error
				updates, stop, err = scopedevents.Subscribe(LegacyEnvironmentID)
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
			}
			statements := []string{
				`PRAGMA foreign_keys = ON`,
				`CREATE TABLE retention_parent (ID INTEGER PRIMARY KEY)`,
				`CREATE TABLE retention_child (ParentID INTEGER REFERENCES retention_parent(ID) DEFERRABLE INITIALLY DEFERRED)`,
				fmt.Sprintf(`CREATE TRIGGER fail_auto_prune_commit AFTER DELETE ON %s BEGIN INSERT INTO retention_child (ParentID) VALUES (123); END`, tenant("mailbox")),
				fmt.Sprintf(`INSERT INTO %s (Name) VALUES ('synthetic-unused')`, tenant("tags")),
			}
			for _, statement := range statements {
				if _, err := db.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			beforeCount, beforeSize, beforeAction := DeletedCount(), getDeletedSize(), dbLastAction.Load()
			previousBroadcast := BroadcastFunc
			pruneEvents := 0
			BroadcastFunc = func(event string, _ any) {
				if event == "prune" {
					pruneEvents++
				}
			}
			defer func() { BroadcastFunc = previousBroadcast }()
			pruneMessages()
			assertRetentionRows(t, oldID, freshID, true)
			if got := DeletedCount(); got != beforeCount {
				t.Errorf("failed commit counted deletions: got %d, want %d", got, beforeCount)
			}
			if got := getDeletedSize(); got != beforeSize {
				t.Errorf("failed commit counted deleted bytes: got %d, want %d", got, beforeSize)
			}
			if got := dbLastAction.Load(); got != beforeAction {
				t.Error("failed commit changed the last database action")
			}
			if pruneEvents != 0 {
				t.Errorf("failed commit broadcast %d prune events", pruneEvents)
			}
			if mode.shared {
				select {
				case <-updates:
					t.Error("failed commit notified its environment")
				default:
				}
			}
			var unusedTags int
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE Name = 'synthetic-unused'`, tenant("tags"))).Scan(&unusedTags); err != nil || unusedTags != 1 {
				t.Errorf("failed commit changed unrelated tags: count=%d, error=%v", unusedTags, err)
			}
			if _, err := db.Exec(`DROP TRIGGER fail_auto_prune_commit`); err != nil {
				t.Fatal(err)
			}
			pruneMessages()
			assertRetentionRows(t, oldID, freshID, false)
			if got := DeletedCount(); got != beforeCount+1 {
				t.Errorf("successful retry deletion count: got %d, want %d", got, beforeCount+1)
			}
			if pruneEvents != 1 {
				t.Errorf("successful retry broadcast %d prune events, want one", pruneEvents)
			}
			if mode.shared {
				select {
				case <-updates:
				default:
					t.Error("successful retry did not notify its environment")
				}
			}
		})
	}
}
