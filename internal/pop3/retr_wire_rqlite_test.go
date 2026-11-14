package pop3

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPOP3RqliteRetrWireCRLFAndSize(t *testing.T) {
	if os.Getenv("MIM_TEST_RQLITE_POP3_WIRE") != "1" {
		t.Skip("requires an isolated loopback rqlite node")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
		t.Fatal("fixture must use its isolated loopback rqlite node")
	}
	certPath, keyPath, roots := pop3TLSCertificate(t)
	addr, worker := pop3TLSWorker(t, "standalone", certPath, keyPath)
	worker.Env = append(worker.Env,
		"MIM_TEST_POP3_TLS_DB="+target.String(),
		fmt.Sprintf("MIM_TEST_POP3_TLS_TENANT=pop3wire_%d", time.Now().UnixNano()),
	)
	startPOP3Worker(t, addr, worker)
	c := connectPOP3TLS(t, addr, roots)
	found := false
	for number := 1; number <= 4; number++ {
		if _, err := fmt.Fprintf(c.conn, "RETR %d\r\n", number); err != nil {
			t.Fatal(err)
		}
		status, err := c.read.ReadLine()
		if err != nil || !strings.HasPrefix(status, "+OK ") {
			t.Fatal("rqlite RETR failed")
		}
		var got strings.Builder
		for {
			line, err := c.read.R.ReadString('\n')
			if err != nil || !strings.HasSuffix(line, "\r\n") {
				t.Fatal("rqlite RETR did not use complete CRLF lines")
			}
			if line == ".\r\n" {
				break
			}
			if strings.HasPrefix(line, ".") {
				if !strings.HasPrefix(line, "..") {
					t.Fatal("rqlite RETR did not escape a leading dot")
				}
				line = line[1:]
			}
			got.WriteString(line)
		}
		if strings.Contains(got.String(), "Subject: POP3 LF fixture") {
			want := strings.ReplaceAll(pop3LFMessage, "\n", "\r\n")
			if got.String() != want || status != fmt.Sprintf("+OK %d octets", len(want)) {
				t.Fatal("rqlite RETR returned the wrong canonical message or size")
			}
			if _, err := fmt.Fprintf(c.conn, "LIST %d\r\n", number); err != nil {
				t.Fatal(err)
			}
			listing, err := c.read.ReadLine()
			if err != nil || listing != fmt.Sprintf("+OK %d %d", number, len(want)) {
				t.Fatal("rqlite LIST returned the wrong canonical size")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("rqlite LF fixture not found")
	}
	c.command(t, "NOOP", "+OK")
	c.command(t, "QUIT", "+OK")
}
