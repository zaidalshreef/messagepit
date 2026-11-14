package smtpd

import (
	"net"
	"sync/atomic"
	"testing"
)

func TestSMTPCRAMRejectsInitialResponseAndRecovers(t *testing.T) {
	for _, initial := range []string{"dGVzdA==", "=", "*"} {
		t.Run(initial, func(t *testing.T) {
			var calls atomic.Int32
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, AuthRequired: true,
				AuthMechs: map[string]bool{"CRAM-MD5": true},
				AuthHandler: func(_ net.Addr, mechanism string, username, _, _ []byte) (bool, error) {
					calls.Add(1)
					return mechanism == "CRAM-MD5" && string(username) == "synthetic-user", nil
				},
			}
			c := newSizeSMTPClient(t, server)
			authExchangeLine(t, c, "AUTH CRAM-MD5 "+initial, 501)
			if calls.Load() != 0 {
				t.Fatal("invalid initial response reached the verifier")
			}
			c.command("MAIL FROM:<sender@example.test>", 530)
			authExchange(t, c, "CRAM-MD5", "synthetic-user", "synthetic-password", 235)
			if calls.Load() != 1 {
				t.Fatal("valid retry did not reach the verifier exactly once")
			}
			c.command("QUIT", 221)
		})
	}
}
