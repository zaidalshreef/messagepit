package pop3

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestPOP3DeletedMessageVisibilityAndReset(t *testing.T) {
	for _, mode := range []string{"plaintext", "tls"} {
		t.Run(mode, func(t *testing.T) {
			certPath, keyPath, roots := pop3TLSCertificate(t)
			if mode == "plaintext" {
				certPath, keyPath = "", ""
			}
			addr, cmd := pop3TLSWorker(t, "standalone", certPath, keyPath)
			startPOP3Worker(t, addr, cmd)
			connect := func() *pop3TLSClient {
				if mode == "tls" {
					return connectPOP3TLS(t, addr, roots)
				}
				return connectPOP3Plaintext(t, addr)
			}
			c := connect()
			stat := func(count, size int) {
				t.Helper()
				if _, err := fmt.Fprint(c.conn, "STAT\r\n"); err != nil {
					t.Fatal("POP3 STAT write failed")
				}
				line, err := c.read.ReadLine()
				if err != nil || line != fmt.Sprintf("+OK %d %d", count, size) {
					t.Fatalf("POP3 STAT returned the wrong count or size: %q", line)
				}
			}
			list := strings.Split(strings.TrimSpace(c.multiline(t, "LIST")), "\n")
			uidl := strings.Split(strings.TrimSpace(c.multiline(t, "UIDL")), "\n")
			if len(list) != 4 || len(uidl) != 4 {
				t.Fatal("fixture did not contain four POP3 messages")
			}
			var total, remaining int
			for i, entry := range list {
				var number, size int
				if _, err := fmt.Sscanf(entry, "%d %d", &number, &size); err != nil || number != i+1 {
					t.Fatalf("unexpected initial LIST entry: %q", entry)
				}
				total += size
				if number != 2 {
					remaining += size
				}
			}
			stat(4, total)
			c.command(t, "DELE 2", "+OK")
			stat(3, remaining)
			for _, check := range []struct {
				command string
				initial []string
			}{{"LIST", list}, {"UIDL", uidl}} {
				got := strings.TrimSpace(c.multiline(t, check.command))
				want := strings.Join([]string{check.initial[0], check.initial[2], check.initial[3]}, "\n")
				if got != want {
					t.Fatalf("%s did not hide message 2 while preserving other message numbers", check.command)
				}
			}
			for _, command := range []string{"LIST 2", "UIDL 2", "RETR 2", "TOP 2 1", "DELE 2"} {
				c.command(t, command, "-ERR")
			}
			_ = c.multiline(t, "RETR 1")
			for _, number := range []string{"1", "3", "4"} {
				c.command(t, "DELE "+number, "+OK")
			}
			stat(0, 0)
			for _, command := range []string{"LIST", "UIDL"} {
				if got := c.multiline(t, command); got != "" {
					t.Fatalf("%s listed messages after all were marked deleted", command)
				}
			}
			c.command(t, "RSET", "+OK")
			stat(4, total)
			if got := strings.TrimSpace(c.multiline(t, "UIDL")); got != strings.Join(uidl, "\n") {
				t.Fatal("RSET did not restore the original message numbers and IDs")
			}
			_ = c.multiline(t, "RETR 2")
			c.command(t, "DELE 4", "+OK")
			c.command(t, "QUIT", "+OK")
			c = connect()
			c.command(t, "STAT", "+OK "+strconv.Itoa(3)+" ")
			c.command(t, "QUIT", "+OK")
		})
	}
}
