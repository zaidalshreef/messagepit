package storage

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/klauspost/compress/zstd"
)

func TestIncomingEmailSourcePreservesAndBoundsStoredData(t *testing.T) {
	for _, compression := range []int{0, 1} {
		t.Run(string(rune('0'+compression)), func(t *testing.T) {
			oldCompression := config.Compression
			config.Compression = compression
			t.Cleanup(func() { config.Compression = oldCompression })
			ctx, id := inboundEmailFixture(t)
			data, err := ReadIncomingEmailSource(ctx, LegacyEnvironmentID, id)
			if err != nil || !bytes.Contains(data, []byte("Synthetic body")) {
				t.Fatalf("stored source was not preserved: %v", err)
			}
			if _, err := ReadIncomingEmailSource(ctx, "different-environment", id); !errors.Is(err, ErrRecordNotFound) {
				t.Fatalf("another environment read the source: %v", err)
			}
			if _, err := db.Exec(`UPDATE mailbox SET Size = ? WHERE ID = ?`, inboundemail.MaxRawBytes+1, id); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadIncomingEmailSource(ctx, LegacyEnvironmentID, id); !errors.Is(err, inboundemail.ErrTooLarge) {
				t.Fatalf("oversized stored source was accepted: %v", err)
			}
			if _, err := db.Exec(`UPDATE mailbox SET Size = ? WHERE ID = ?`, len(data)-1, id); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadIncomingEmailSource(ctx, LegacyEnvironmentID, id); !errors.Is(err, inboundemail.ErrInvalid) {
				t.Fatalf("mismatched stored size was accepted: %v", err)
			}
		})
	}
}

func TestIncomingEmailSourceRejectsOversizedCompressedAndCorruptData(t *testing.T) {
	ctx, id := inboundEmailFixture(t)
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	oversized := encoder.EncodeAll(bytes.Repeat([]byte("x"), inboundemail.MaxRawBytes+1), nil)
	encoder.Close()
	if _, err := db.Exec(`UPDATE mailbox SET Size = 1 WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox_data SET Email = ?, Compressed = 1 WHERE ID = ?`, oversized, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadIncomingEmailSource(context.Background(), LegacyEnvironmentID, id); !errors.Is(err, inboundemail.ErrTooLarge) {
		t.Fatalf("oversized decompressed source was accepted: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox_data SET Email = ?, Compressed = 1 WHERE ID = ?`, []byte("not-zstd"), id); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadIncomingEmailSource(ctx, LegacyEnvironmentID, id); !errors.Is(err, inboundemail.ErrInvalid) {
		t.Fatalf("corrupt compressed source was accepted: %v", err)
	}
}

func TestIncomingEmailSourcePreservesUncompressedUnicodeAndNUL(t *testing.T) {
	oldCompression := config.Compression
	config.Compression = 0
	t.Cleanup(func() { config.Compression = oldCompression })
	ctx, _ := inboundEmailFixture(t)
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Synthetic\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nمرحبا\x00after")
	id, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ReadIncomingEmailSource(ctx, LegacyEnvironmentID, id)
	if err != nil || !bytes.Equal(read, raw) {
		t.Fatalf("uncompressed Unicode or NUL was changed: %v", err)
	}
}
