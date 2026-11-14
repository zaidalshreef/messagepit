// Package testutil contains helpers used only by repository tests.
package testutil

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// OpenSQLiteFixture opens an existing synthetic database and applies the
// timeout to every physical connection without changing application settings.
func OpenSQLiteFixture(t testing.TB, path string, timeout time.Duration) *sql.DB {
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
