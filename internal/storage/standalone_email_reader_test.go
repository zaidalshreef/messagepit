package storage

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestStandaloneEmailReader(t *testing.T) {
	if strings.HasPrefix(os.Getenv("MP_TEST_DATABASE"), "http") {
		target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
		if os.Getenv("MIM_TEST_RQLITE_POP3_READER") != "1" || err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
			t.Skip("requires an isolated loopback rqlite node")
		}
	}
	oldCompression := config.Compression
	defer func() { config.Compression = oldCompression }()
	for _, compression := range []int{0, 1} {
		t.Run(fmt.Sprintf("compression_%d", compression), func(t *testing.T) {
			config.Compression = compression
			setup(fmt.Sprintf("pop3_stream_%d", compression))
			defer Close()
			random := make([]byte, 256<<10)
			if _, err := rand.New(rand.NewSource(2026)).Read(random); err != nil {
				t.Fatal(err)
			}
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: streaming fixture\r\n\r\n" + base64.StdEncoding.EncodeToString(random))
			id, err := Store(&body, nil)
			if err != nil || id == "" {
				t.Fatal("synthetic message could not be stored")
			}
			r, stored, err := OpenStandaloneEmailReader(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			var expectedStored int64
			if err := db.QueryRow(fmt.Sprintf(`SELECT length(CAST(Email AS BLOB)) FROM %s WHERE ID = ?`, tenant("mailbox_data")), id).Scan(&expectedStored); err != nil || stored != expectedStored {
				t.Fatal("reader returned an incorrect stored length")
			}
			got, err := io.ReadAll(r)
			if closeErr := r.Close(); err != nil || closeErr != nil || !bytes.Equal(got, body) {
				t.Fatalf("chunked reader did not reproduce stored MIME: read=%d want=%d error=%v close=%v", len(got), len(body), err, closeErr)
			}
			ctx, cancel := context.WithCancel(context.Background())
			r, _, err = OpenStandaloneEmailReader(ctx, id)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			if _, err := r.Read(make([]byte, 1)); err != nil {
				cancel()
				t.Fatal(err)
			}
			cancel()
			_, err = r.Read(make([]byte, 1))
			_ = r.Close()
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("reader did not preserve cancellation: %v", err)
			}
			if _, _, err := OpenStandaloneEmailReader(context.Background(), "missing-message"); err == nil {
				t.Fatal("reader opened a missing message")
			}
			if compression == 1 {
				if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Email = ? WHERE ID = ?`, tenant("mailbox_data")), []byte("invalid compressed data"), id); err != nil {
					t.Fatal(err)
				}
				r, _, err := OpenStandaloneEmailReader(context.Background(), id)
				if err == nil {
					_, err = io.Copy(io.Discard, r)
					_ = r.Close()
				}
				if err == nil {
					t.Fatal("corrupt compressed message was accepted")
				}
			}
		})
	}
}

func TestStandaloneEmailReaderRejectsSharedModes(t *testing.T) {
	oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
	defer func() { config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal }()
	for _, mode := range []struct {
		name        string
		open, local bool
	}{
		{"open", true, false},
		{"local", false, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			config.OpenWorkspace, config.LocalAuth = mode.open, mode.local
			if _, _, err := OpenStandaloneEmailReader(context.Background(), "synthetic"); err == nil {
				t.Fatal("unscoped reader was available in a shared workspace")
			}
		})
	}
}
