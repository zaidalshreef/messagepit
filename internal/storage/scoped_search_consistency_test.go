package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestScopedSearchCountMatchesPageDuringCaptures(t *testing.T) {
	for _, mode := range []struct {
		name       string
		disableWAL bool
	}{{"wal", false}, {"rollback_journal", true}} {
		t.Run(mode.name, func(t *testing.T) {
			previous := config.DisableWAL
			config.DisableWAL = mode.disableWAL
			defer func() { config.DisableWAL = previous }()
			testScopedSearchCountMatchesPageDuringCaptures(t, mode.name)
		})
	}
}

func testScopedSearchCountMatchesPageDuringCaptures(t *testing.T, mode string) {
	setup("scoped_search_consistency_" + mode)
	defer Close()
	if sqlDriver != "sqlite" {
		t.Skip("shared search snapshots require SQLite")
	}
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Concurrent search")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environments: %v", err)
	}
	env := envs[0].ID
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: concurrent-search\r\n\r\nconcurrent-search")
	type fixture struct {
		kind   string
		store  func() (string, error)
		search func(int, int) (int, int, error)
	}
	fixtures := []fixture{
		{"email", func() (string, error) { return StoreInEnvironment(ctx, env, &message, nil) }, func(start, limit int) (int, int, error) {
			items, total, err := SearchEnvironmentMessages(env, "concurrent-search", "", start, 0, limit)
			return len(items), total, err
		}},
		{"sms", func() (string, error) { return StoreSMSInEnvironment(ctx, env, "a", "b", "concurrent-search", "", "") }, func(start, limit int) (int, int, error) {
			items, total, err := SearchEnvironmentSMS(env, "concurrent-search", start, limit)
			return len(items), total, err
		}},
		{"webhook", func() (string, error) {
			return StoreWebhookInEnvironment(ctx, env, "POST", "/concurrent-search", "", nil, []byte("concurrent-search"), "text/plain", "")
		}, func(start, limit int) (int, int, error) {
			items, total, err := SearchEnvironmentWebhooks(env, "concurrent-search", start, limit)
			return len(items), total, err
		}},
	}
	for _, f := range fixtures {
		t.Run(f.kind, func(t *testing.T) {
			if _, err := f.store(); err != nil {
				t.Fatal(err)
			}
			stop := make(chan struct{})
			done := make(chan error, 1)
			var writes atomic.Int64
			go func() {
				for {
					select {
					case <-stop:
						done <- nil
						return
					default:
					}
					id, err := f.store()
					if err == nil {
						err = DeleteEnvironmentRecord(ctx, f.kind, id, env)
					}
					if err != nil {
						done <- err
						return
					}
					writes.Add(1)
				}
			}()
			defer func() {
				close(stop)
				if err := <-done; err != nil {
					t.Errorf("capture writer: %v", err)
				}
			}()
			for index := range 1000 {
				start, limit := index%3, 1
				if index%3 == 0 {
					limit = 100
				}
				length, total, err := f.search(start, limit)
				want := max(0, min(limit, total-start))
				if err != nil || length != want {
					t.Fatalf("search returned %d records, total %d, start %d, limit %d after %d writes: %v", length, total, start, limit, writes.Load(), err)
				}
			}
			if writes.Load() == 0 {
				t.Fatal("capture writer did not run")
			}
		})
	}
}

func TestScopedSearchSnapshotWithIndependentSQLiteWriter(t *testing.T) {
	previousDisableWAL := config.DisableWAL
	config.DisableWAL = false
	defer func() { config.DisableWAL = previousDisableWAL }()
	setup("scoped_search_external_writer")
	defer Close()
	if sqlDriver != "sqlite" {
		t.Skip("shared search snapshots require SQLite")
	}
	other, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	if _, err := other.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := other.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("expected a WAL-backed synthetic database, got %q: %v", mode, err)
	}
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Independent writer")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environments: %v", err)
	}
	env := envs[0].ID
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: snapshot-marker\r\n\r\nsnapshot-marker")
	emailID, err := StoreInEnvironment(ctx, env, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	smsID, err := StoreSMSInEnvironment(ctx, env, "a", "b", "snapshot-marker", "", "")
	if err != nil {
		t.Fatal(err)
	}
	hookID, err := StoreWebhookInEnvironment(ctx, env, "POST", "/capture", "", nil, []byte("snapshot-marker"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct {
		name, table, column, id string
		search                  func() (int, int, error)
	}{
		{"email", "mailbox", "SearchText", emailID, func() (int, int, error) {
			items, total, err := SearchEnvironmentMessages(env, "snapshot-marker", "", 0, 0, 10)
			return len(items), total, err
		}},
		{"sms", "sms_mailbox", "Body", smsID, func() (int, int, error) {
			items, total, err := SearchEnvironmentSMS(env, "snapshot-marker", 0, 10)
			return len(items), total, err
		}},
		{"webhook", "webhook_requests", "Body", hookID, func() (int, int, error) {
			items, total, err := SearchEnvironmentWebhooks(env, "snapshot-marker", 0, 10)
			return len(items), total, err
		}},
	} {
		t.Run(f.name, func(t *testing.T) {
			stop := make(chan struct{})
			done := make(chan error, 1)
			var writes atomic.Int64
			go func() {
				query := fmt.Sprintf(`UPDATE %s SET %s = ? WHERE ID = ?`, tenant(f.table), f.column)
				for index := 0; ; index++ {
					select {
					case <-stop:
						done <- nil
						return
					default:
					}
					value := "snapshot-marker"
					if index%2 == 0 {
						value = "different"
					}
					if _, err := other.Exec(query, value, f.id); err != nil {
						done <- err
						return
					}
					writes.Add(1)
				}
			}()
			defer func() {
				close(stop)
				if err := <-done; err != nil {
					t.Errorf("independent writer: %v", err)
				}
			}()
			for range 1000 {
				length, total, err := f.search()
				if err != nil || length != total {
					t.Fatalf("search returned %d records but total %d after %d independent writes: %v", length, total, writes.Load(), err)
				}
			}
			if writes.Load() == 0 {
				t.Fatal("independent writer did not run")
			}
		})
	}
}
