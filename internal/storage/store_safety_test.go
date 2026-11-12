package storage

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestStoreRollsBackSummaryOnDataFailure(t *testing.T) {
	for _, tc := range []struct {
		name        string
		compression int
	}{
		{"uncompressed", 0},
		{"compressed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previousCompression := config.Compression
			config.Compression = tc.compression
			defer func() { config.Compression = previousCompression }()
			setup("store_atomic_" + tc.name)
			defer Close()

			message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic\r\n")
			trigger := fmt.Sprintf(`CREATE TRIGGER fail_store_data BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("mailbox_data"))
			if _, err := db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			if _, err := Store(&message, nil); err == nil {
				t.Error("capture succeeded despite an injected data failure")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			for _, table := range []string{"mailbox", "mailbox_data"} {
				var remaining int
				if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&remaining); err != nil || remaining != 0 {
					t.Errorf("failed capture left %s records or retained the connection: count=%d error=%v", table, remaining, err)
				}
			}
			if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_store_data`); err != nil {
				t.Fatal(err)
			}
			id, err := Store(&message, nil)
			if err != nil {
				t.Fatalf("retry after data failure: %v", err)
			}
			raw, err := GetMessageRaw(id)
			if err != nil || !bytes.Equal(raw, message) {
				t.Fatalf("retrieved retry did not match captured message: error=%v", err)
			}
		})
	}
}

func TestScopedStoreRejectsMissingEnvironmentWithoutPartialCapture(t *testing.T) {
	setup("store_missing_environment")
	defer Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\n\r\nSynthetic\r\n")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := StoreInEnvironment(ctx, "missing-environment", &message, nil); err == nil {
		t.Error("capture unexpectedly accepted an unavailable environment")
	}
	for _, table := range []string{"mailbox", "mailbox_data"} {
		var remaining int
		if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&remaining); err != nil || remaining != 0 {
			t.Errorf("rejected scoped capture left %s records or retained the connection: count=%d error=%v", table, remaining, err)
		}
	}
}
