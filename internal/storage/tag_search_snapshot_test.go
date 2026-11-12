package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"modernc.org/sqlite"
)

var tagSnapshotFunctionNumber atomic.Uint64

func TestScopedEmailSearchKeepsTagsInSnapshot(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce, enterOnce sync.Once
	function := fmt.Sprintf("devlab_tag_snapshot_gate_%d", tagSnapshotFunctionNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		enterOnce.Do(func() { close(entered) })
		select {
		case <-release:
			return args[0], nil
		case <-time.After(5 * time.Second):
			return nil, fmt.Errorf("snapshot gate timed out")
		}
	}); err != nil {
		t.Fatal(err)
	}
	oldDisableWAL := config.DisableWAL
	config.DisableWAL = false
	defer func() { config.DisableWAL = oldDisableWAL }()
	setup("tag_snapshot")
	defer Close()
	if sqlDriver != "sqlite" {
		t.Skip("shared search snapshots require SQLite")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	group, err := CreateGroup(ctx, "Tag snapshot")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: VersionOne\r\n\r\nsnapshot-marker")
	id, err := StoreInEnvironment(ctx, envs[0].ID, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(id, []string{"VersionOne"}); err != nil {
		t.Fatal(err)
	}
	mailbox := tenant("mailbox")
	backing := mailbox + "_snapshot_backing"
	if _, err := db.Exec(`ALTER TABLE ` + mailbox + ` RENAME TO ` + backing); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW ` + mailbox + ` AS SELECT Created, ID, MessageID, ` + function + `(Subject) AS Subject, Metadata, Size, Inline, Attachments, Read, Snippet, SearchText FROM ` + backing
	if _, err := db.Exec(view); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	type result struct {
		items []MessageSummary
		total int
		err   error
	}
	done := make(chan result, 1)
	go func() {
		items, total, err := SearchEnvironmentMessagesContext(ctx, envs[0].ID, "snapshot-marker", "", 0, 0, 10)
		done <- result{items, total, err}
	}()
	defer releaseOnce.Do(func() { close(release) })
	select {
	case <-entered:
	case got := <-done:
		t.Fatalf("search ended before reaching the snapshot gate: %v", got.err)
	case <-ctx.Done():
		t.Fatal("search did not reach the snapshot gate")
	}
	tx, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, query := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE ` + backing + ` SET Subject = ? WHERE ID = ?`, []any{"VersionTwo", id}},
		{`UPDATE ` + tenant("tags") + ` SET Name = ? WHERE Name = ?`, []any{"VersionTwo", "VersionOne"}},
	} {
		updated, err := tx.ExecContext(ctx, query.sql, query.args...)
		if err != nil {
			t.Fatal(err)
		}
		if count, err := updated.RowsAffected(); err != nil || count != 1 {
			t.Fatalf("synthetic update affected %d rows: %v", count, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case got := <-done:
		if got.err != nil || got.total != 1 || len(got.items) != 1 {
			t.Fatalf("search returned %d items, total %d and %v", len(got.items), got.total, got.err)
		}
		if got.items[0].Subject != "VersionOne" || len(got.items[0].Tags) != 1 || got.items[0].Tags[0] != "VersionOne" {
			t.Errorf("search mixed subject %q and tags %v from different snapshots", got.items[0].Subject, got.items[0].Tags)
		}
	case <-ctx.Done():
		t.Fatal("search did not finish")
	}
}
