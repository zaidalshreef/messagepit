package pop3

import (
	"bufio"
	"fmt"
	"net"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/auth"
	"github.com/coreydaley/messagepit/internal/storage"
)

type shortPOP3ReadDeadline struct{ net.Conn }

func (c shortPOP3ReadDeadline) SetReadDeadline(time.Time) error {
	return c.Conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
}

func TestPOP3OversizedCommandDeadlinePreservesDeletion(t *testing.T) {
	oldDB, oldCredentials := config.Database, auth.POP3Credentials
	defer func() { config.Database, auth.POP3Credentials = oldDB, oldCredentials }()
	config.Database = filepath.Join(t.TempDir(), "pop3-deadline.db")
	if err := auth.SetPOP3Auth("synthetic-user:synthetic-password"); err != nil {
		t.Fatal(err)
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic\r\n")
	id, err := storage.Store(&body, nil)
	if err != nil {
		t.Fatal(err)
	}
	server, client := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); handleClient(shortPOP3ReadDeadline{server}) }()
	defer func() { _ = client.Close(); <-done }()
	c := &pop3TLSClient{conn: client, read: textproto.NewReader(bufio.NewReader(client))}
	if greeting, err := c.read.ReadLine(); err != nil || !strings.HasPrefix(greeting, "+OK") {
		t.Fatal("POP3 greeting failed")
	}
	c.command(t, "USER synthetic-user", "+OK")
	c.command(t, "PASS synthetic-password", "+OK")
	c.command(t, "DELE 1", "+OK")
	if _, err := fmt.Fprintf(client, "QUIT%s", strings.Repeat(" ", 8192)); err != nil {
		t.Fatal("incomplete oversized command could not be sent")
	}
	if _, err := c.read.ReadLine(); err == nil {
		t.Fatal("expired command deadline left the POP3 session open")
	} else if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		t.Fatal("client timed out before the server enforced its deadline")
	}
	if _, err := storage.GetMessageRaw(id); err != nil {
		t.Fatal("expired command deadline committed the pending deletion")
	}
}
