package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"modernc.org/sqlite"
)

func TestAutomaticPruneDoesNotUseStaleSelection(t *testing.T) {
	for _, mode := range []struct {
		name   string
		shared bool
	}{{"standalone", false}, {"workspace", true}} {
		t.Run(mode.name, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var released sync.Once
			var used atomic.Bool
			function := fmt.Sprintf("devlab_retention_gate_%d", time.Now().UnixNano())
			if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
				if used.CompareAndSwap(false, true) {
					close(entered)
					select {
					case <-release:
					case <-time.After(10 * time.Second):
						return nil, errors.New("synthetic retention gate timed out")
					}
				}
				return args[0], nil
			}); err != nil {
				t.Fatal(err)
			}
			databasePath := filepath.Join(t.TempDir(), "retention-race.db")
			t.Setenv("MP_TEST_DATABASE", databasePath)
			oldID, freshID := retentionFixture(t, "retention_selection_race")
			config.LocalAuth = mode.shared
			defer released.Do(func() { close(release) })
			mailbox, saved := tenant("mailbox"), tenant("mailbox_saved")
			for _, statement := range []string{
				fmt.Sprintf(`ALTER TABLE %s RENAME TO %s`, mailbox, saved),
				fmt.Sprintf(`CREATE VIEW %s AS SELECT %s(ID) AS ID, Size, Created FROM %s`, mailbox, function, saved),
				fmt.Sprintf(`CREATE TRIGGER retention_view_delete INSTEAD OF DELETE ON %s BEGIN DELETE FROM %s WHERE ID = OLD.ID; END`, mailbox, saved),
			} {
				if _, err := db.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			before := DeletedCount()
			done := make(chan struct{})
			go func() { pruneMessages(); close(done) }()
			select {
			case <-entered:
			case <-time.After(10 * time.Second):
				t.Fatal("cleanup did not select a candidate")
			}

			// Commit another operation after selection started, but before the
			// cleanup can write. The remaining email is now within the limit.
			other, err := sql.Open("sqlite", "file:"+databasePath+"?cache=private")
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			tx, err := other.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			for _, table := range []string{tenant("mailbox_data"), saved} {
				if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, table), freshID); err != nil {
					t.Fatalf("concurrent synthetic deletion: %v", err)
				}
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			released.Do(func() { close(release) })
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("cleanup did not finish after concurrent deletion")
			}
			for _, table := range []string{saved, tenant("mailbox_data")} {
				var count int
				if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, table), oldID).Scan(&count); err != nil || count != 1 {
					t.Errorf("cleanup removed a message after the count fell to the limit: %s count=%d error=%v", table, count, err)
				}
			}
			if got := DeletedCount(); got != before {
				t.Errorf("cleanup counted a stale deletion: before=%d after=%d", before, got)
			}
		})
	}
}
