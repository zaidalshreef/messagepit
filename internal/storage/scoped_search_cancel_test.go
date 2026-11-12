package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestScopedSearchCancellationWhileWaitingForDatabase(t *testing.T) {
	setup("scoped_search_cancellation")
	defer Close()
	if sqlDriver != "sqlite" {
		t.Skip("shared searches require SQLite")
	}
	searches := []struct {
		name string
		run  func(context.Context) (int, int, error)
	}{
		{"email", func(ctx context.Context) (int, int, error) {
			items, count, err := SearchEnvironmentMessagesContext(ctx, "environment", "test", "", 0, 0, 10)
			return len(items), count, err
		}},
		{"sms", func(ctx context.Context) (int, int, error) {
			items, count, err := SearchEnvironmentSMSContext(ctx, "environment", "test", 0, 10)
			return len(items), count, err
		}},
		{"webhook", func(ctx context.Context) (int, int, error) {
			items, count, err := SearchEnvironmentWebhooksContext(ctx, "environment", "test", 0, 10)
			return len(items), count, err
		}},
	}
	for _, search := range searches {
		t.Run(search.name, func(t *testing.T) {
			tx, err := db.BeginTx(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			type result struct {
				items, count int
				err          error
			}
			done := make(chan result, 1)
			waitCount := db.Stats().WaitCount
			go func() {
				items, count, err := search.run(ctx)
				done <- result{items, count, err}
			}()
			deadline := time.Now().Add(2 * time.Second)
			for db.Stats().WaitCount == waitCount && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if db.Stats().WaitCount == waitCount {
				cancel()
				_ = tx.Rollback()
				<-done
				t.Fatal("search did not wait for the held database connection")
			}
			cancel()
			select {
			case got := <-done:
				if !errors.Is(got.err, context.Canceled) || got.items != 0 || got.count != 0 {
					t.Fatalf("canceled search returned %+v", got)
				}
			case <-time.After(time.Second):
				_ = tx.Rollback()
				<-done
				t.Fatal("search did not stop while waiting for the database")
			}
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := search.run(context.Background()); err != nil {
				t.Fatalf("database remained unavailable after cancellation: %v", err)
			}
		})
	}
}
