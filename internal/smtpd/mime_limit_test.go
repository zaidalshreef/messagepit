package smtpd

import (
	"context"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func smtpMultipart(parts int) []byte {
	var b strings.Builder
	b.WriteString("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: synthetic multipart\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=B\r\n\r\n")
	for i := 0; i < parts; i++ {
		b.WriteString("--B\r\nContent-Type: text/plain\r\n\r\nsynthetic\r\n")
	}
	b.WriteString("--B--\r\n")
	return []byte(b.String())
}

func TestSMTPRejectsExcessMIMEPartsBeforeRelay(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldRelay, oldRelayAll, oldMatching, oldForward := config.SMTPRelayConfig, config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SMTPRelayConfig, config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = oldRelay, oldRelayAll, oldMatching, oldForward
	})
	for _, mode := range []string{"standalone relay", "standalone matching", "standalone forward", "workspace"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "smtp-mime-limit.db"), "", false, mode == "workspace", 0
			config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = false, nil, config.SMTPForwardConfigStruct{}
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			environment := ""
			if config.OpenWorkspace {
				environment = storage.LegacyEnvironmentID
			}

			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			accepted := make(chan bool, 1)
			go func() {
				connection, err := listener.Accept()
				if err == nil {
					_ = connection.Close()
				}
				accepted <- err == nil
			}()
			host, portText, err := net.SplitHostPort(listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			port, err := strconv.Atoi(portText)
			if err != nil {
				t.Fatal(err)
			}
			config.SMTPRelayConfig = config.SMTPRelayConfigStruct{Host: host, Port: port, ForwardSMTPErrors: true}
			switch mode {
			case "standalone relay", "workspace":
				config.SMTPRelayAll = true
			case "standalone matching":
				config.SMTPRelayMatchingRegexp = regexp.MustCompile(`.*`)
			case "standalone forward":
				config.SMTPForwardConfig = config.SMTPForwardConfigStruct{Host: host, Port: port, To: "receiver@example.test", ForwardSMTPErrors: true}
			}
			id, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"receiver@example.test"}, smtpMultipart(1001), nil, environment, nil)
			_ = listener.Close()
			if <-accepted {
				t.Error("rejected message reached the synthetic relay")
			}
			if id != "" || err == nil || !strings.HasPrefix(err.Error(), "554 5.6.0") {
				t.Fatalf("excess MIME parts did not return a permanent SMTP rejection: id=%q error=%v", id, err)
			}
			if got := storage.CountTotal(); got != 0 {
				t.Fatalf("rejected message left %d captures", got)
			}

			config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = false, nil, config.SMTPForwardConfigStruct{}
			id, err = saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"receiver@example.test"}, smtpMultipart(2), nil, environment, nil)
			if err != nil || id == "" {
				t.Fatalf("normal SMTP capture after rejection failed: %v", err)
			}
			if _, err := storage.ReadMessageContext(context.Background(), id); err != nil {
				t.Fatalf("normal capture was not readable: %v", err)
			}
		})
	}
}
