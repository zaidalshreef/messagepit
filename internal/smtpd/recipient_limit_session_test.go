package smtpd

import (
	"fmt"
	"testing"
)

func TestSMTPSessionRecipientLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		configured int
		allowed    int
	}{
		{"default", 0, 100},
		{"configured", 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newSizeSMTPClient(t, &Server{Hostname: "localhost", DisableReverseDNS: true, MaxRecipients: tc.configured})
			c.command("MAIL FROM:<sender@example.test>", 250)
			for i := 0; i < tc.allowed; i++ {
				c.command(fmt.Sprintf("RCPT TO:<recipient%d@example.test>", i), 250)
			}
			c.command("RCPT TO:<overflow@example.test>", 452)
			c.command("RSET", 250)
			c.command("MAIL FROM:<sender@example.test>", 250)
			c.command("RCPT TO:<recipient@example.test>", 250)
			c.command("QUIT", 221)
		})
	}
}
