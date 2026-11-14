package pop3

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

type afterPOP3StatusConn struct {
	net.Conn
	afterStatus func()
}

func (c *afterPOP3StatusConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if err == nil && c.afterStatus != nil && bytes.HasPrefix(p, []byte("+OK ")) {
		hook := c.afterStatus
		c.afterStatus = nil
		hook()
	}
	return n, err
}

func TestPOP3RetrClosesAfterPostStatusReadFailure(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "pop3-stream-failure.db")
	defer func() { config.Database = oldDB }()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	raw := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic\r\n")
	id, err := storage.Store(&raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	deleteResult := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		server, err := listener.Accept()
		if err != nil {
			deleteResult <- err
			return
		}
		defer server.Close()
		conn := &afterPOP3StatusConn{Conn: server, afterStatus: func() { deleteResult <- storage.DeleteMessages([]string{id}) }}
		marked := []string{}
		handleTransactionCommand(conn, "RETR", []string{"1"}, []message{{ID: id}}, &marked)
	}()
	defer func() { _ = listener.Close(); <-done }()
	client, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(client)
	status, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(status, "+OK ") {
		t.Fatal("RETR did not send its positive status before the injected failure")
	}
	if data, err := io.ReadAll(reader); err != nil || len(data) != 0 {
		t.Fatal("failed RETR did not close the connection without a false terminator")
	}
	if err := <-deleteResult; err != nil {
		t.Fatal("synthetic mid-stream deletion failed")
	}
}
