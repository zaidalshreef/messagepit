package storage

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"
)

func TestScopedListCancellationWhileWaitingForDatabase(t *testing.T) {
	setup("scoped_list_cancellation")
	defer Close()
	if sqlDriver != "sqlite" {
		t.Skip("shared lists require SQLite")
	}
	lists := []struct {
		name string
		run  func(context.Context) (int, error)
	}{
		{"email", func(ctx context.Context) (int, error) {
			items, err := ListEnvironmentMessagesContext(ctx, "environment", 0, 0, 10)
			return len(items), err
		}},
		{"sms", func(ctx context.Context) (int, error) {
			items, err := ListEnvironmentSMSContext(ctx, "environment", 0, 10)
			return len(items), err
		}},
		{"webhook", func(ctx context.Context) (int, error) {
			items, err := ListEnvironmentWebhooksContext(ctx, "environment", 0, 10)
			return len(items), err
		}},
	}
	for _, list := range lists {
		t.Run(list.name, func(t *testing.T) {
			tx, err := db.BeginTx(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			type result struct {
				items int
				err   error
			}
			done := make(chan result, 1)
			waitCount := db.Stats().WaitCount
			go func() {
				items, err := list.run(ctx)
				done <- result{items, err}
			}()
			deadline := time.Now().Add(2 * time.Second)
			for db.Stats().WaitCount == waitCount && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if db.Stats().WaitCount == waitCount {
				cancel()
				_ = tx.Rollback()
				<-done
				t.Fatal("list did not wait for the held database connection")
			}
			cancel()
			select {
			case got := <-done:
				if !errors.Is(got.err, context.Canceled) || got.items != 0 {
					t.Fatalf("canceled list returned %+v", got)
				}
			case <-time.After(time.Second):
				_ = tx.Rollback()
				<-done
				t.Fatal("list did not stop while waiting for the database")
			}
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			if _, err := list.run(context.Background()); err != nil {
				t.Fatalf("database remained unavailable after cancellation: %v", err)
			}
		})
	}
}

var listTagCancelFunctionNumber atomic.Uint64

func TestScopedEmailListCancelsDuringTagLookup(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var armed atomic.Bool
	var releaseOnce sync.Once
	function := fmt.Sprintf("devlab_list_tag_gate_%d", listTagCancelFunctionNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(5 * time.Second):
				return nil, fmt.Errorf("tag gate timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	setup("list_tag_cancellation")
	defer Close()
	if sqlDriver != "sqlite" {
		t.Skip("shared lists require SQLite")
	}
	ctx := context.Background()
	group, err := CreateGroup(ctx, "List tag cancellation")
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
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: synthetic\r\n\r\nSynthetic body")
	id, err := StoreInEnvironment(ctx, envs[0].ID, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(id, []string{"SyntheticTag"}); err != nil {
		t.Fatal(err)
	}
	tags, backing := tenant("tags"), tenant("tags")+"_backing"
	if _, err := db.Exec(`ALTER TABLE ` + tags + ` RENAME TO ` + backing); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE VIEW ` + tags + ` AS SELECT ID, EnvironmentID, ` + function + `(Name) AS Name FROM ` + backing); err != nil {
		t.Fatal(err)
	}
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		items []MessageSummary
		err   error
	}
	done := make(chan result, 1)
	armed.Store(true)
	go func() {
		items, err := ListEnvironmentMessagesContext(requestCtx, envs[0].ID, 0, 0, 10)
		done <- result{items, err}
	}()
	defer releaseOnce.Do(func() { close(release) })
	select {
	case <-entered:
	case got := <-done:
		t.Fatalf("list ended before tag lookup: %v", got.err)
	case <-time.After(5 * time.Second):
		t.Fatal("list did not reach tag lookup")
	}
	cancel()
	releaseOnce.Do(func() { close(release) })
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) || len(got.items) != 0 {
			t.Fatalf("canceled tag lookup returned %d items and %v", len(got.items), got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tag lookup did not finish after cancellation")
	}
	items, err := ListEnvironmentMessagesContext(ctx, envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 1 || len(items[0].Tags) != 1 || items[0].Tags[0] != "SyntheticTag" {
		t.Errorf("email list did not recover after cancellation: items=%d, error=%v", len(items), err)
	}
}
