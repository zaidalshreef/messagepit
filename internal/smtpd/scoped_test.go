package smtpd

import (
	"context"
	"database/sql"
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
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScopedSMTPRechecksCredentialAtStore(t *testing.T) {
	previousDB, previousTenant, previousLocal, previousOpen, previousLogging := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, logger.NoLogging
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, logger.NoLogging = filepath.Join(t.TempDir(), "smtp-inflight.db"), "", true, false, true
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, logger.NoLogging = previousDB, previousTenant, previousLocal, previousOpen, previousLogging
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "SMTP in-flight")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	issued, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "SMTP", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := serviceauth.Authenticate(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	username := "smtp"
	save := func() error {
		_, err := saveToDatabase(&net.TCPAddr{}, "a@example.test", []string{"b@example.test"}, message, &username, envs[0].ID, &verified)
		return err
	}
	if err := save(); err != nil {
		t.Fatalf("active SMTP credential was rejected: %v", err)
	}
	if err := storage.RevokeServiceToken(ctx, envs[0].ID, issued.ID); err != nil {
		t.Fatal(err)
	}
	if err := save(); !errors.Is(err, serviceauth.ErrUnauthorized) {
		t.Fatalf("revoked SMTP credential reached storage: %v", err)
	}
	items, err := storage.ListEnvironmentMessages(envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("SMTP capture count after revocation: %d, %v", len(items), err)
	}
}

func TestScopedSMTPAuthenticationAndRevocation(t *testing.T) {
	previousLocal, previousDB, previousLogging, previousDebug := config.LocalAuth, config.Database, logger.NoLogging, Debug
	config.LocalAuth = true
	config.Database = filepath.Join(t.TempDir(), "smtp.db")
	logger.NoLogging, Debug = true, true
	t.Cleanup(func() {
		config.LocalAuth, config.Database, logger.NoLogging, Debug = previousLocal, previousDB, previousLogging, previousDebug
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "SMTP")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Scoped")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environments: %+v %v", envs, err)
	}
	issued, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "SMTP", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, viewer, err := storage.IssueServiceToken(ctx, envs[0].ID, "Reader", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	username := "mpt_" + issued.ID
	if ok, _ := authHandler(nil, "PLAIN", []byte(username), []byte(viewer), nil); ok {
		t.Fatal("viewer token authenticated for SMTP capture")
	}
	if ok, _ := authHandler(nil, "PLAIN", []byte("wrong"), []byte(secret), nil); ok {
		t.Fatal("token authenticated with an unrelated username")
	}
	if ok, _ := authHandler(nil, "PLAIN", []byte(username), []byte("invalid-token"), nil); ok {
		t.Fatal("invalid token authenticated for SMTP capture")
	}
	var mu sync.Mutex
	var lines []string
	server := &Server{
		Hostname: "localhost", DisableReverseDNS: true, AuthHandler: authHandler,
		AuthMechs: map[string]bool{"PLAIN": true, "CRAM-MD5": false}, AuthRequired: true,
		MsgIDHandler: mailHandler,
		LogRead:      func(_, _, line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() },
	}
	clientConn, serverConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.newSession(serverConn).serve()
	}()
	defer func() {
		_ = clientConn.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("SMTP test session did not stop")
		}
	}()
	client, err := smtp.NewClient(clientConn, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Auth(smtp.PlainAuth("", username, secret, "localhost")); err != nil {
		t.Fatalf("SMTP authentication failed: %v", err)
	}
	send := func() error {
		if err := client.Mail("sender@example.com"); err != nil {
			return err
		}
		if err := client.Rcpt("recipient@example.com"); err != nil {
			return err
		}
		writer, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := io.WriteString(writer, "From: sender@example.com\r\nTo: recipient@example.com\r\nSubject: Scoped SMTP\r\nX-MessagePit-Correlation-ID: smtp-flow\r\n\r\nmessage\r\n"); err != nil {
			return err
		}
		return writer.Close()
	}
	if err := send(); err != nil {
		t.Fatalf("scoped SMTP capture failed: %v", err)
	}
	if err := storage.RevokeServiceToken(ctx, envs[0].ID, issued.ID); err != nil {
		t.Fatal(err)
	}
	if err := send(); err == nil {
		t.Fatal("an open SMTP session continued to write after revocation")
	}
	_ = client.Quit()
	items, err := storage.ListEnvironmentMessages(envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("scoped messages: %+v %v", items, err)
	}
	correlated, err := storage.ListCorrelatedRecords(ctx, envs[0].ID, "smtp-flow")
	if err != nil || len(correlated) != 1 || correlated[0].ID != items[0].ID || correlated[0].Kind != "messages" {
		t.Fatalf("SMTP correlation: %+v %v", correlated, err)
	}
	legacy, err := storage.ListEnvironmentMessages(storage.LegacyEnvironmentID, 0, 0, 10)
	if err != nil || len(legacy) != 0 {
		t.Fatalf("scoped message entered legacy mailbox: %+v %v", legacy, err)
	}
	mu.Lock()
	logs := strings.Join(lines, "\n")
	mu.Unlock()
	encodedAuth := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + secret))
	if strings.Contains(logs, secret) || strings.Contains(logs, encodedAuth) {
		t.Fatal("SMTP debug logs exposed the service token")
	}
}

func TestScopedSMTPCredentialsSelectTheirOwnEnvironment(t *testing.T) {
	previousLocal, previousDB, previousTenant, previousLogging := config.LocalAuth, config.Database, config.TenantID, logger.NoLogging
	config.LocalAuth, config.Database, config.TenantID = true, filepath.Join(t.TempDir(), "smtp-projects.db"), ""
	logger.NoLogging = true
	t.Cleanup(func() {
		config.LocalAuth, config.Database, config.TenantID, logger.NoLogging = previousLocal, previousDB, previousTenant, previousLogging
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "SMTP projects")
	if err != nil {
		t.Fatal(err)
	}
	type credential struct {
		environment, username, secret string
	}
	var credentials []credential
	for _, name := range []string{"Project A", "Project B"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("project fixture has no default environment")
		}
		token, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "SMTP", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		credentials = append(credentials, credential{envs[0].ID, "mpt_" + token.ID, secret})
	}
	server := &Server{
		Hostname: "localhost", DisableReverseDNS: true, AuthHandler: authHandler,
		AuthMechs: map[string]bool{"PLAIN": true, "CRAM-MD5": false}, AuthRequired: true,
		MsgIDHandler: mailHandler,
	}
	for _, credential := range credentials {
		clientConn, serverConn := net.Pipe()
		go server.newSession(serverConn).serve()
		client, err := smtp.NewClient(clientConn, "localhost")
		if err != nil {
			clientConn.Close()
			t.Fatal(err)
		}
		if err := client.Auth(smtp.PlainAuth("", credential.username, credential.secret, "localhost")); err != nil {
			client.Close()
			t.Fatal("scoped SMTP authentication failed")
		}
		if err := client.Mail("sender@example.test"); err != nil {
			client.Close()
			t.Fatal(err)
		}
		if err := client.Rcpt("recipient@example.test"); err != nil {
			client.Close()
			t.Fatal(err)
		}
		writer, err := client.Data()
		if err != nil {
			client.Close()
			t.Fatal(err)
		}
		message := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: SMTP scope\r\n" +
			"X-MessagePit-Environment-ID: " + credentials[0].environment + "\r\n\r\nSynthetic message\r\n"
		if _, err := io.WriteString(writer, message); err != nil {
			client.Close()
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			client.Close()
			t.Fatal(err)
		}
		_ = client.Quit()
	}
	clientConn, serverConn := net.Pipe()
	go server.newSession(serverConn).serve()
	client, err := smtp.NewClient(clientConn, "localhost")
	if err != nil {
		clientConn.Close()
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Auth(smtp.PlainAuth("", credentials[0].username, credentials[0].secret, "localhost")); err != nil {
		t.Fatal("scoped SMTP authentication failed before expiry")
	}
	db, err := sql.Open("sqlite", "file:"+config.Database+"?mode=rw")
	if err != nil {
		t.Fatal(err)
	}
	tokenID := strings.TrimPrefix(credentials[0].username, "mpt_")
	if _, err := db.Exec(`UPDATE service_tokens SET Expires = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), tokenID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if ok, _ := authHandler(nil, "PLAIN", []byte(credentials[0].username), []byte(credentials[0].secret), nil); ok {
		t.Fatal("expired token authenticated a new SMTP session")
	}
	sendAfterExpiry := func() error {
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
		if _, err := io.WriteString(writer, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Expired\r\n\r\nSynthetic message\r\n"); err != nil {
			return err
		}
		return writer.Close()
	}
	if err := sendAfterExpiry(); err == nil {
		t.Fatal("expired token captured a message on an open SMTP connection")
	}
	for _, credential := range credentials {
		messages, err := storage.ListEnvironmentMessages(credential.environment, 0, 0, 10)
		if err != nil || len(messages) != 1 {
			t.Fatalf("scoped SMTP capture count: %d, error %v", len(messages), err)
		}
	}
	legacy, err := storage.ListEnvironmentMessages(storage.LegacyEnvironmentID, 0, 0, 10)
	if err != nil || len(legacy) != 0 {
		t.Fatal("scoped SMTP capture entered the legacy mailbox")
	}
}
