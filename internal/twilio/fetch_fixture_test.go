package twilio

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// openFetchFixtureDB configures each test-only connection to wait for a
// transient SQLite writer. The application database configuration is unchanged.
func openFetchFixtureDB(t *testing.T, path string, timeout time.Duration) *sql.DB {
	t.Helper()
	filePath := filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" && !strings.HasPrefix(filePath, "/") {
		filePath = "/" + filePath
	}
	dsn := url.URL{Scheme: "file", Path: filePath}
	query := dsn.Query()
	query.Set("mode", "rw")
	query.Set("_pragma", fmt.Sprintf("busy_timeout(%d)", timeout.Milliseconds()))
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return db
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
