package smtpd

import (
	"bytes"
	"context"
	"net"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/sirupsen/logrus"
)

func TestScopedSMTPLogsOmitMessageDetails(t *testing.T) {
	previousLocal, previousDatabase, previousRecipients := config.LocalAuth, config.Database, config.SMTPAllowedRecipientsRegexp
	config.LocalAuth = true
	config.Database = filepath.Join(t.TempDir(), "logging.db")
	config.SMTPAllowedRecipientsRegexp = regexp.MustCompile(`^allowed@example\.test$`)
	t.Cleanup(func() {
		config.LocalAuth, config.Database, config.SMTPAllowedRecipientsRegexp = previousLocal, previousDatabase, previousRecipients
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Log test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Log test")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("project fixture has no default environment")
	}
	_, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "SMTP log test", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, err := serviceauth.Authenticate(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	log := logger.Log()
	previousLevel, previousOutput := log.GetLevel(), log.Out
	log.SetOutput(&logs)
	log.SetLevel(logrus.DebugLevel)
	defer func() { log.SetLevel(previousLevel); log.SetOutput(previousOutput) }()

	origin := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 12345}
	message := []byte("From: private-sender@example.test\r\nTo: private-recipient@example.test\r\nSubject: private-subject\r\n\r\nSynthetic body\r\n")
	if _, err := saveToDatabase(origin, "private-sender@example.test", []string{"private-bcc@example.test"}, message, nil, envs[0].ID, &token); err != nil {
		t.Fatal(err)
	}
	badMessage := []byte("private-malformed-header\r\n\r\nbody")
	if _, err := saveToDatabase(origin, "private-sender@example.test", nil, badMessage, nil, envs[0].ID, &token); err == nil {
		t.Fatal("malformed message was accepted")
	}
	if handlerRcpt(origin, "private-sender@example.test", "private-rejected@example.test") {
		t.Fatal("recipient restriction did not reject the synthetic address")
	}
	for _, sensitive := range []string{"private-sender", "private-recipient", "private-bcc", "private-subject", "private-malformed-header", "private-rejected"} {
		if strings.Contains(logs.String(), sensitive) {
			t.Error("scoped SMTP logs exposed message details")
		}
	}
}

func TestSharedSMTPWireLogsRedactDetailsAndKeepResponseCodes(t *testing.T) {
	previousLocal := config.LocalAuth
	config.LocalAuth = true
	defer func() { config.LocalAuth = previousLocal }()
	var logs bytes.Buffer
	log := logger.Log()
	previousLevel, previousOutput := log.GetLevel(), log.Out
	log.SetOutput(&logs)
	log.SetLevel(logrus.DebugLevel)
	defer func() { log.SetLevel(previousLevel); log.SetOutput(previousOutput) }()
	previousBroadcast := storage.BroadcastClientErrorFunc
	var broadcasts []string
	storage.BroadcastClientErrorFunc = func(_, _, _, message string) { broadcasts = append(broadcasts, message) }
	defer func() { storage.BroadcastClientErrorFunc = previousBroadcast }()

	logSMTPRead("127.0.0.1", "READ", "MAIL FROM:<private-sender@example.test>")
	logSMTPWrite("127.0.0.1", "WRITE", "550 private-response-detail")
	output := logs.String()
	if strings.Contains(output, "private-sender") || strings.Contains(output, "private-response-detail") {
		t.Fatal("shared SMTP wire log disclosed command or response details")
	}
	if !strings.Contains(output, "550") {
		t.Fatal("shared SMTP wire log lost its response code")
	}
	if len(broadcasts) != 0 {
		t.Fatal("shared SMTP response entered an instance-wide broadcast")
	}

	logs.Reset()
	config.LocalAuth = false
	logSMTPRead("127.0.0.1", "READ", "NOOP legacy-detail")
	if !strings.Contains(logs.String(), "NOOP legacy-detail") {
		t.Fatal("standalone SMTP debug logging changed")
	}
	logSMTPWrite("127.0.0.1", "WRITE", "550 legacy-error")
	if len(broadcasts) != 1 || broadcasts[0] != "550 legacy-error" {
		t.Fatal("standalone SMTP error broadcast changed")
	}
}
