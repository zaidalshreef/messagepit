package smtpd

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/smtp"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

type smtpLoginAuth struct{ username, password string }

func (a smtpLoginAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", nil, nil
}

func (a smtpLoginAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch string(challenge) {
	case "Username:":
		return []byte(a.username), nil
	case "Password:":
		return []byte(a.password), nil
	default:
		return nil, errors.New("unexpected SMTP authentication challenge")
	}
}

func TestScopedSMTPSameCredential(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "smtp-token.db"), "", true, false
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic SMTP")
	if err != nil {
		t.Fatal(err)
	}
	type credential struct{ environment, id, secret string }
	var credentials []credential
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("project environment unavailable")
		}
		token, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "SMTP", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		credentials = append(credentials, credential{envs[0].ID, token.ID, secret})
	}
	_, viewer, err := storage.IssueServiceToken(ctx, credentials[0].environment, "Viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, username, password string
		want                     bool
	}{
		{"same credential", credentials[0].secret, credentials[0].secret, true},
		{"existing username", "mpt_" + credentials[0].id, credentials[0].secret, true},
		{"different credentials", credentials[0].secret, credentials[1].secret, false},
		{"wrong secret", credentials[0].secret, credentials[0].secret + "x", false},
		{"viewer", viewer, viewer, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if ok, _ := authHandler(nil, "PLAIN", []byte(tc.username), []byte(tc.password), nil); ok != tc.want {
				t.Fatalf("authentication = %v, want %v", ok, tc.want)
			}
		})
	}
	var mu sync.Mutex
	var logs, identities []string
	server := &Server{
		Hostname: "localhost", DisableReverseDNS: true, AuthHandler: authHandler,
		AuthIdentity: scopedSMTPIdentity, AuthMechs: map[string]bool{"PLAIN": true, "LOGIN": true, "CRAM-MD5": false}, AuthRequired: true,
		LogRead: func(_, _, line string) { mu.Lock(); logs = append(logs, line); mu.Unlock() },
		MsgIDHandler: func(addr net.Addr, from string, to []string, data []byte, identity *string) (string, error) {
			if identity == nil {
				return "", errors.New("missing SMTP identity")
			}
			mu.Lock()
			identities = append(identities, *identity)
			mu.Unlock()
			return mailHandler(addr, from, to, data, identity)
		},
	}
	send := func(t *testing.T, credential credential, auth smtp.Auth, revoke bool) {
		t.Helper()
		clientConn, serverConn := net.Pipe()
		done := make(chan struct{})
		go func() { defer close(done); server.newSession(serverConn).serve() }()
		client, err := smtp.NewClient(clientConn, "localhost")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = client.Close(); <-done }()
		if err := client.Auth(auth); err != nil {
			t.Fatalf("SMTP authentication failed: %v", err)
		}
		capture := func() error {
			if err := client.Mail("sender@example.test"); err != nil {
				return err
			}
			if err := client.Rcpt("recipient@example.test"); err != nil {
				return err
			}
			writer, err := client.Data()
			if err != nil {
				return err
			}
			if _, err := io.WriteString(writer, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody\r\n"); err != nil {
				return err
			}
			return writer.Close()
		}
		if err := capture(); err != nil {
			t.Fatalf("SMTP capture failed: %v", err)
		}
		if revoke {
			if err := storage.RevokeServiceToken(ctx, credential.environment, credential.id); err != nil {
				t.Fatal(err)
			}
			if err := capture(); err == nil {
				t.Fatal("revoked SMTP session captured a message")
			}
		}
		_ = client.Quit()
	}
	send(t, credentials[0], smtp.PlainAuth("", credentials[0].secret, credentials[0].secret, "localhost"), true)
	send(t, credentials[1], smtpLoginAuth{credentials[1].secret, credentials[1].secret}, false)
	send(t, credentials[1], smtp.PlainAuth("", "mpt_"+credentials[1].id, credentials[1].secret, "localhost"), false)
	for index, credential := range credentials {
		items, err := storage.ListEnvironmentMessages(credential.environment, 0, 0, 10)
		if err != nil || len(items) != index+1 {
			t.Fatalf("environment %d has %d captures: %v", index, len(items), err)
		}
		for _, item := range items {
			message, err := storage.ReadMessage(item.ID)
			if err != nil || message.Username != "smtp" {
				t.Fatalf("captured SMTP identity was not sanitized: %v", err)
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(identities) != 4 || identities[0] != "mpt_"+credentials[0].id || identities[1] != identities[0] || identities[2] != "mpt_"+credentials[1].id || identities[3] != identities[2] {
		t.Fatal("SMTP session retained an unexpected identity")
	}
	logged := strings.Join(logs, "\n")
	for _, credential := range credentials {
		if strings.Contains(logged, credential.secret) || strings.Contains(logged, base64.StdEncoding.EncodeToString([]byte(credential.secret))) || strings.Contains(logged, base64.StdEncoding.EncodeToString([]byte("\x00"+credential.secret+"\x00"+credential.secret))) {
			t.Fatal("SMTP debug logs exposed a credential")
		}
	}
}
