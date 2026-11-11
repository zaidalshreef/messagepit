package cmd

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestOfflineAdministratorRecoveryDoesNotInitializeAnotherTenant(t *testing.T) {
	oldDB, oldTenant, oldAuth := config.Database, config.TenantID, config.LocalAuth
	oldUser, oldPassword := config.LocalAdminUsername, config.LocalAdminPassword
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth = oldDB, oldTenant, oldAuth
		config.LocalAdminUsername, config.LocalAdminPassword = oldUser, oldPassword
	})

	database := filepath.Join(t.TempDir(), "recovery.db")
	config.Database, config.TenantID, config.LocalAuth = database, config.DBTenantID("qa-team"), true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := storage.BootstrapLocalAdmin(ctx, "qaadmin", "original-test-password"); err != nil {
		storage.Close()
		t.Fatal(err)
	}
	previousSession, err := storage.AuthenticateLocalUser(ctx, "qaadmin", "original-test-password")
	storage.Close()
	if err != nil {
		t.Fatal(err)
	}

	schema := func() []string {
		t.Helper()
		conn, err := sql.Open("sqlite", "file:"+database+"?mode=ro")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		rows, err := conn.Query(`SELECT type || ':' || name FROM sqlite_master ORDER BY type, name`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return names
	}
	recoverAdmin := func(path, tenantID, username, password string) error {
		config.TenantID, config.LocalAdminUsername, config.LocalAdminPassword = tenantID, username, password
		return localResetCmd.RunE(localResetCmd, []string{path})
	}

	before := schema()
	for _, tc := range []struct {
		name, path, tenant, username, password string
	}{
		{"missing database", filepath.Join(t.TempDir(), "missing.db"), "qa-team", "qaadmin", "recovered-test-password"},
		{"invalid password", database, "qa-team", "qaadmin", "short"},
		{"missing account", database, "qa-team", "missing", "recovered-test-password"},
		{"wrong tenant", database, "other-tenant", "qaadmin", "recovered-test-password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := recoverAdmin(tc.path, tc.tenant, tc.username, tc.password); err == nil {
				t.Fatal("invalid recovery unexpectedly succeeded")
			}
			if !reflect.DeepEqual(before, schema()) {
				t.Fatal("failed recovery changed the database schema")
			}
			if tc.name == "missing database" {
				if _, err := os.Stat(tc.path); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("recovery created a missing database")
				}
			}
		})
	}
	if t.Failed() {
		return
	}
	if err := recoverAdmin(database, "qa-team", "qaadmin", "recovered-test-password"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, schema()) {
		t.Fatal("successful recovery changed the database schema")
	}
	config.Database, config.TenantID, config.LocalAuth = database, config.DBTenantID("qa-team"), true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	if storage.LocalUserActive(ctx, previousSession) {
		storage.Close()
		t.Fatal("recovery did not invalidate the previous session")
	}
	if _, err := storage.AuthenticateLocalUser(ctx, "qaadmin", "original-test-password"); !errors.Is(err, storage.ErrLocalCredentials) {
		storage.Close()
		t.Fatal("original password still authenticates")
	}
	if _, err := storage.AuthenticateLocalUser(ctx, "qaadmin", "recovered-test-password"); err != nil {
		storage.Close()
		t.Fatal("recovered password could not authenticate")
	}
	storage.Close()

	// URI-sensitive path characters must refer to the selected file, not a
	// truncated or neighboring database.
	original, err := os.ReadFile(database)
	if err != nil {
		t.Fatal(err)
	}
	specialPath := filepath.Join(t.TempDir(), "recovery ?#%.db")
	if err := os.WriteFile(specialPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := recoverAdmin(specialPath, "qa-team", "qaadmin", "special-test-password"); err != nil {
		t.Fatalf("recovery for a special-character path failed: %v", err)
	}
	after, err := os.ReadFile(database)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("recovery changed the original database instead of the selected file")
	}
	uriPath := filepath.ToSlash(specialPath)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath}
	conn, err := sql.Open("sqlite", uri.String()+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var version int
	if err := conn.QueryRow(`SELECT Version FROM qa_team_local_users WHERE Username = 'qaadmin'`).Scan(&version); err != nil || version != 3 {
		t.Fatalf("selected database was not updated: version %d, error %v", version, err)
	}
}
