package pop3

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/server/apiv1"
)

func TestPOP3ConcurrentMaildropReproducer(t *testing.T) {
	if os.Getenv("MIM_TEST_POP3_CONCURRENT") != "1" {
		t.Skip("known standalone maildrop isolation gap; enable the documented reproducer")
	}
	certPath, keyPath, roots := pop3TLSCertificate(t)
	addr, cmd := pop3TLSWorker(t, "standalone", certPath, keyPath)
	startPOP3Worker(t, addr, cmd)
	c1 := connectPOP3TLS(t, addr, roots)
	c2 := connectPOP3TLS(t, addr, roots)
	c1.command(t, "STAT", "+OK 4 ")
	c2.command(t, "STAT", "+OK 4 ")
	uids := map[string]string{}
	for _, line := range strings.Split(c2.multiline(t, "UIDL"), "\n") {
		parts := strings.Fields(line)
		if len(parts) == 2 {
			uids[parts[0]] = parts[1]
		}
	}
	if len(uids) != 4 {
		t.Fatal("synthetic POP3 snapshot is incomplete")
	}
	// An interrupted transaction must not apply a pending deletion.
	c1.command(t, "DELE 1", "+OK")
	if err := c1.conn.(*tls.Conn).CloseWrite(); err != nil {
		t.Fatal("POP3 disconnect failed")
	}
	if _, err := c1.read.ReadLine(); !errors.Is(err, io.EOF) {
		t.Fatal("disconnected POP3 session did not close")
	}
	_ = c2.multiline(t, "RETR 1")
	// A different concurrent session can nevertheless delete that snapshot's message.
	c3 := connectPOP3TLS(t, addr, roots)
	c3.command(t, "DELE 1", "+OK")
	c3.command(t, "QUIT", "+OK")
	if _, err := c3.read.ReadLine(); !errors.Is(err, io.EOF) {
		t.Fatal("POP3 update did not finish")
	}
	c2.command(t, "STAT", "+OK 4 ")
	c2.command(t, "RETR 1", "-ERR")

	// Exercise the actual standalone HTTP delete handler against the same SQLite file.
	var dbPath string
	for _, entry := range cmd.Env {
		if value, ok := strings.CutPrefix(entry, "MIM_TEST_POP3_TLS_DB="); ok {
			dbPath = value
		}
	}
	if dbPath == "" {
		t.Fatal("synthetic database path missing")
	}
	oldDB, oldLocal, oldOpen := config.Database, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() { config.Database, config.LocalAuth, config.OpenWorkspace = oldDB, oldLocal, oldOpen })
	config.Database, config.LocalAuth, config.OpenWorkspace = dbPath, false, false
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	httpServer := httptest.NewServer(http.HandlerFunc(apiv1.DeleteMessages))
	defer httpServer.Close()
	body, err := json.Marshal(map[string][]string{"IDs": {uids["2"]}})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodDelete, httpServer.URL+"/api/v1/messages", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response, err := httpServer.Client().Do(request)
	if err != nil {
		t.Fatal("synthetic HTTP delete failed")
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal("synthetic HTTP delete was rejected")
	}
	c2.command(t, "STAT", "+OK 4 ")
	c2.command(t, "RETR 2", "-ERR")
	c2.command(t, "QUIT", "+OK")
	t.Error("concurrent POP3 and HTTP deletions invalidated an authenticated POP3 maildrop snapshot")
}
