package mailgun

import (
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
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
	"modernc.org/sqlite"
)

var recipientStartupGate atomic.Uint64

// Pause the real startup data migration while the recipient fixture creates
// its synthetic failure trigger. The original failure's writer is unknown.
func TestRecipientFixtureWaitsForStartupMigration(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldWAL := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = oldDB, oldTenant, oldLocal, oldOpen, oldWAL
	})
	config.Database = filepath.Join(t.TempDir(), "recipient-startup.db")
	config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = "", false, false, false

	entered, release := make(chan struct{}, 1), make(chan struct{})
	function := fmt.Sprintf("recipient_startup_writer_%d", recipientStartupGate.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return int64(0), nil
		case <-time.After(8 * time.Second):
			return nil, fmt.Errorf("synthetic startup writer timed out")
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	storage.Close()
	preparation, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	reset, err := preparation.Exec(`UPDATE settings SET Value = NULL WHERE Key = 'DeletedSize'`)
	if err != nil {
		preparation.Close()
		t.Fatal(err)
	}
	if count, err := reset.RowsAffected(); err != nil || count != 1 {
		preparation.Close()
		t.Fatalf("could not reset startup setting: %v", err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER pause_recipient_startup BEFORE INSERT ON settings WHEN NEW.Key = 'DeletedSize' BEGIN SELECT %s(); END`, function)
	if _, err := preparation.Exec(trigger); err != nil {
		preparation.Close()
		t.Fatal(err)
	}
	if err := preparation.Close(); err != nil {
		t.Fatal(err)
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("startup migration did not enter the synthetic writer gate")
	}

	query := `CREATE TRIGGER fail_second_recipient BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`
	short := testutil.OpenSQLiteFixture(t, config.Database, 75*time.Millisecond)
	defer short.Close()
	_, err = short.Exec(query)
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code() != 5 {
		t.Fatalf("a sustained lock did not return SQLITE_BUSY: %v", err)
	}
	var count int
	if err := short.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='fail_second_recipient'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("the failed fixture write changed the database: %v", err)
	}
	fixture := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
	defer func() {
		releaseOnce.Do(func() { close(release) })
		_ = fixture.Close()
	}()
	started, result := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		_, err := fixture.Exec(query)
		result <- err
	}()
	<-started
	select {
	case err := <-result:
		t.Fatalf("fixture trigger returned while the startup writer held the lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("fixture trigger did not recover after the writer committed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fixture trigger did not finish after the writer was released")
	}
	if err := short.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='fail_second_recipient'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("the fixture trigger was not installed after recovery: %v", err)
	}
}
