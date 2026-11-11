package smtpd

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestSMTPCommandLineSizeBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		line    string
		tooLong bool
	}{
		{"at limit", strings.Repeat("x", (16<<10)-2) + "\r\n", false},
		{"over limit", strings.Repeat("x", (16<<10)-1) + "\r\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &session{srv: &Server{}, br: bufio.NewReader(strings.NewReader(tc.line))}
			line, err := s.readLine()
			if tc.tooLong {
				if !errors.Is(err, errCommandLineTooLong) {
					t.Fatalf("oversized line returned %v", err)
				}
			} else if err != nil || len(line) != (16<<10)-2 {
				t.Fatalf("line at the limit was rejected: %v", err)
			}
		})
	}
}

func TestOversizedCommandAndAuthenticationLinesCloseConnection(t *testing.T) {
	for _, tc := range []struct {
		name string
		auth bool
	}{
		{"command", false},
		{"authentication response", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &Server{AuthHandler: testAuthHandler, AuthMechs: map[string]bool{"LOGIN": true}}
			conn := newConn(t, server)
			defer conn.Close()
			if tc.auth {
				cmdCode(t, conn, "AUTH LOGIN", "334")
			}
			if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			written := make(chan struct{})
			go func() {
				_, _ = io.WriteString(conn, strings.Repeat("x", 32<<10)) // No newline.
				close(written)
			}()
			reader := bufio.NewReader(conn)
			response, err := reader.ReadString('\n')
			if err != nil || !strings.HasPrefix(response, "500 ") {
				t.Fatalf("oversized %s was not rejected promptly: response=%q error=%v", tc.name, response, err)
			}
			if _, err := reader.ReadString('\n'); err == nil {
				t.Fatal("connection remained usable after an oversized line")
			}
			<-written
		})
	}
}
