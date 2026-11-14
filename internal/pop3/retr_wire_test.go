package pop3

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

type failingPOP3Reader struct{ err error }

func (r failingPOP3Reader) Read([]byte) (int, error) { return 0, r.err }

type failingPOP3Writer struct{ err error }

func (w failingPOP3Writer) Write([]byte) (int, error) { return 0, w.err }

func TestPOP3WireStreamingAndFailures(t *testing.T) {
	var wire bytes.Buffer
	source := io.MultiReader(strings.NewReader("first\r"), strings.NewReader("\n.dot\n"), strings.NewReader(".\nlast"))
	if err := sendMultilineReader(&wire, source); err != nil || wire.String() != "first\r\n..dot\r\n..\r\nlast\r\n" {
		t.Fatalf("incorrect streamed line framing: %q, %v", wire.String(), err)
	}
	readErr := errors.New("synthetic read failure")
	if err := sendMultilineReader(io.Discard, io.MultiReader(strings.NewReader("first\r\n"), failingPOP3Reader{readErr})); !errors.Is(err, readErr) {
		t.Fatalf("stream did not preserve read failure: %v", err)
	}
	writeErr := errors.New("synthetic write failure")
	if err := sendMultilineReader(failingPOP3Writer{writeErr}, strings.NewReader("first\r\n")); !errors.Is(err, writeErr) {
		t.Fatalf("stream did not preserve write failure: %v", err)
	}
}

func TestPOP3WireSizeAcrossChunks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chunks []string
		want   int
	}{
		{"empty", nil, 0},
		{"split-crlf", []string{"a\r", "\nb\n", ".c"}, len("a\r\nb\r\n.c\r\n")},
		{"trailing-blank", []string{"a\r\n", "\r\n"}, len("a\r\n\r\n")},
		{"bare-cr", []string{"a\r"}, len("a\r\r\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var counter wireSizeCounter
			for _, chunk := range tc.chunks {
				_, _ = counter.Write([]byte(chunk))
			}
			if counter.total() != uint64(tc.want) {
				t.Fatalf("incorrect canonical size: got %d want %d", counter.total(), tc.want)
			}
		})
	}
}

func TestPOP3RetrWireCRLFAndSizes(t *testing.T) {
	for _, mode := range []string{"plaintext", "tls"} {
		t.Run(mode, func(t *testing.T) {
			certPath, keyPath, roots := pop3TLSCertificate(t)
			if mode == "plaintext" {
				certPath, keyPath = "", ""
			}
			addr, worker := pop3TLSWorker(t, "standalone", certPath, keyPath)
			startPOP3Worker(t, addr, worker)
			var c *pop3TLSClient
			if mode == "tls" {
				c = connectPOP3TLS(t, addr, roots)
			} else {
				c = connectPOP3Plaintext(t, addr)
			}
			ids := strings.Split(strings.TrimSpace(c.multiline(t, "UIDL")), "\n")
			if len(ids) != 4 {
				t.Fatal("fixture did not contain four messages")
			}
			var dbPath string
			for _, entry := range worker.Env {
				if value, found := strings.CutPrefix(entry, "MIM_TEST_POP3_TLS_DB="); found {
					dbPath = value
				}
			}
			db, err := sql.Open("sqlite", dbPath)
			if err != nil || dbPath == "" {
				t.Fatal("synthetic database unavailable")
			}
			t.Cleanup(func() { _ = db.Close() })
			var total int
			for i, entry := range ids {
				fields := strings.Fields(entry)
				if len(fields) != 2 || fields[0] != strconv.Itoa(i+1) {
					t.Fatal("unexpected UIDL response")
				}
				var stored []byte
				var compressed int
				if err := db.QueryRow(`SELECT Email, Compressed FROM mailbox_data WHERE ID = ?`, fields[1]).Scan(&stored, &compressed); err != nil {
					t.Fatal("synthetic capture could not be read")
				}
				encodedBefore := bytes.Clone(stored)
				if i == 0 {
					if _, err := db.Exec(`UPDATE mailbox_data SET Email = ?, Compressed = 1 WHERE ID = ?`, []byte("invalid synthetic compressed data"), fields[1]); err != nil {
						t.Fatal("synthetic retrieval failure could not be installed")
					}
					c.command(t, "RETR 1", "-ERR")
					c.command(t, "NOOP", "+OK")
					if _, err := db.Exec(`UPDATE mailbox_data SET Email = ?, Compressed = ? WHERE ID = ?`, encodedBefore, compressed, fields[1]); err != nil {
						t.Fatal("synthetic retrieval failure could not be repaired")
					}
				}
				if compressed == 1 {
					decoder, err := zstd.NewReader(bytes.NewReader(stored))
					if err != nil {
						t.Fatal(err)
					}
					stored, err = io.ReadAll(decoder)
					decoder.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
				var original, want string
				switch {
				case strings.Contains(string(stored), "Subject: POP3 TLS fixture"):
					original = pop3TLSHeaders + "\r\n" + pop3TLSBody
					want = original
				case strings.Contains(string(stored), "Subject: POP3 LF fixture"):
					original = pop3LFMessage
					want = strings.ReplaceAll(pop3LFMessage, "\n", "\r\n")
				case strings.Contains(string(stored), "Subject: POP3 edge fixture"):
					original, want = pop3EdgeMessage, pop3EdgeMessage+"\r\n"
				case strings.Contains(string(stored), "Subject: POP3 trailing fixture"):
					original, want = pop3TrailingMessage, pop3TrailingMessage
				default:
					t.Fatal("unexpected captured fixture")
				}
				if string(stored) != original {
					t.Fatal("stored MIME changed before retrieval")
				}
				if _, err := fmt.Fprintf(c.conn, "RETR %d\r\n", i+1); err != nil {
					t.Fatal(err)
				}
				status, err := c.read.ReadLine()
				if err != nil || status != fmt.Sprintf("+OK %d octets", len(want)) {
					t.Errorf("RETR %d reported the wrong canonical size: %q", i+1, status)
				}
				var got strings.Builder
				for {
					line, err := c.read.R.ReadString('\n')
					if err != nil {
						t.Fatal("incomplete RETR wire response")
					}
					if !strings.HasSuffix(line, "\r\n") {
						t.Error("RETR emitted a line without CRLF")
					}
					if line == ".\r\n" {
						break
					}
					if strings.HasPrefix(line, ".") {
						if !strings.HasPrefix(line, "..") {
							t.Fatal("RETR emitted an unescaped leading dot")
						}
						line = line[1:]
					}
					got.WriteString(line)
				}
				if got.String() != want {
					t.Errorf("RETR %d wire content or termination changed", i+1)
				}
				total += len(want)
				if _, err := fmt.Fprintf(c.conn, "LIST %d\r\n", i+1); err != nil {
					t.Fatal(err)
				}
				status, err = c.read.ReadLine()
				if err != nil || status != fmt.Sprintf("+OK %d %d", i+1, len(want)) {
					t.Errorf("LIST %d reported the wrong canonical size: %q", i+1, status)
				}
				var after []byte
				if err := db.QueryRow(`SELECT Email FROM mailbox_data WHERE ID = ?`, fields[1]).Scan(&after); err != nil || !bytes.Equal(after, encodedBefore) {
					t.Fatal("stored MIME changed after retrieval")
				}
			}
			if _, err := fmt.Fprint(c.conn, "STAT\r\n"); err != nil {
				t.Fatal(err)
			}
			status, err := c.read.ReadLine()
			if err != nil || status != fmt.Sprintf("+OK 4 %d", total) {
				t.Errorf("STAT reported the wrong canonical size: %q", status)
			}
			c.command(t, "NOOP", "+OK")
			c.command(t, "QUIT", "+OK")
		})
	}
}
