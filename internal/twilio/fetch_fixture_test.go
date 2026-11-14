package twilio

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/testutil"
)

// openFetchFixtureDB configures each test-only connection to wait for a
// transient SQLite writer. The application database configuration is unchanged.
func openFetchFixtureDB(t *testing.T, path string, timeout time.Duration) *sql.DB {
	t.Helper()
	return testutil.OpenSQLiteFixture(t, path, timeout)
}

func TestFetchFixtureUsesTimeoutOnFreshConnectionsAndEscapedPath(t *testing.T) {
	name := "synthetic ?#% database.db"
	if runtime.GOOS == "windows" {
		name = "synthetic #% database.db"
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	db := openFetchFixtureDB(t, path, 250*time.Millisecond)
	defer db.Close()
	db.SetMaxIdleConns(0)
	for range 2 {
		var timeout int
		if err := db.QueryRow(`PRAGMA busy_timeout`).Scan(&timeout); err != nil || timeout != 250 {
			t.Fatalf("a fresh fixture connection has timeout %d: %v", timeout, err)
		}
	}
	if _, err := db.Exec(`CREATE TABLE synthetic (value TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fixture opened a different path: %v", err)
	}
}
