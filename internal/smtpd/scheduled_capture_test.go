package smtpd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
)

type smtpScheduleFixture struct {
	environment string
	other       string
	token       *storage.ServiceToken
}

func newSMTPScheduleFixture(t *testing.T, mode string) smtpScheduleFixture {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging
	oldIgnore, oldRelay, oldMatching, oldForward := config.IgnoreDuplicateIDs, config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging = filepath.Join(t.TempDir(), "smtp-schedule.db"), "", mode == "local", mode == "open", 0, true
	config.IgnoreDuplicateIDs, config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = false, false, nil, config.SMTPForwardConfigStruct{}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging
		config.IgnoreDuplicateIDs, config.SMTPRelayAll, config.SMTPRelayMatchingRegexp, config.SMTPForwardConfig = oldIgnore, oldRelay, oldMatching, oldForward
	})
	fixture := smtpScheduleFixture{}
	if mode == "standalone" {
		return fixture
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic scheduled SMTP")
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range []*string{&fixture.environment, &fixture.other} {
		project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", i))
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("fixture environment missing")
		}
		*target = envs[0].ID
	}
	if mode == "local" {
		token, _, err := storage.IssueServiceToken(ctx, fixture.environment, "SMTP writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		fixture.token = &token
	}
	return fixture
}

func (fixture smtpScheduleFixture) send(headers string) (string, error) {
	message := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Scheduled SMTP\r\nMessage-ID: <scheduled-smtp@example.test>\r\n" + headers + "\r\nSynthetic body\r\n"
	return saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test", "blind@example.test"}, []byte(message), nil, fixture.environment, fixture.token)
}

func TestSMTPScheduledCaptureModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			id, err := fixture.send("X-Mailgun-Deliver-By: " + due.Format(time.RFC1123Z) + "\r\n")
			if err != nil || id == "" {
				t.Fatalf("scheduled SMTP request failed: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
			if err != nil || len(queued) != 1 || queued[0].ID != id || !queued[0].Due.Equal(due) || queued[0].Count != 1 {
				t.Fatalf("SMTP message did not enter the queue: %v", err)
			}
			if mode == "standalone" {
				if storage.CountTotal() != 0 {
					t.Fatal("scheduled SMTP message was captured before its due time")
				}
			} else {
				if messages, err := storage.ListEnvironmentMessages(fixture.environment, 0, 0, 10); err != nil || len(messages) != 0 {
					t.Fatal("scheduled SMTP message appeared before its due time")
				}
				if other, err := storage.ListScheduledEmails(context.Background(), fixture.other); err != nil || len(other) != 0 {
					t.Fatal("scheduled SMTP message crossed environments")
				}
			}
		})
	}
}

func TestSMTPScheduledValidation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
			for _, header := range []string{
				"X-Mailgun-Deliver-By: tomorrow\r\n",
				"X-Mailgun-Deliver-By: \r\n",
				"X-Mailgun-Deliver-By: 14 Nov 2026 10:30:00 +1260\r\n",
				"X-Mailgun-Deliver-By: " + time.Now().Add(8*24*time.Hour).UTC().Format(time.RFC1123Z) + "\r\n",
				"X-Mailgun-Deliver-By: " + due + "\r\nX-MAILGUN-DELIVER-BY: " + due + "\r\n",
			} {
				if _, err := fixture.send(header); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
					t.Fatalf("invalid schedule was not rejected: %v", err)
				}
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 0 {
				t.Fatal("invalid schedule changed the queue")
			}
			if storage.CountTotal() != 0 {
				t.Fatal("invalid schedule captured a message")
			}
			past := time.Now().Add(-time.Minute).UTC().Format(time.RFC1123Z)
			if id, err := fixture.send("X-Mailgun-Deliver-By: " + past + "\r\n"); err != nil || id == "" {
				t.Fatalf("past SMTP schedule did not capture immediately: %v", err)
			}
			if storage.CountTotal() != 1 {
				t.Fatal("past schedule did not create exactly one capture")
			}
		})
	}
}

func TestSMTPScheduledDuplicateIDsSurviveRestart(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	config.IgnoreDuplicateIDs = true
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	for i := 0; i < 2; i++ {
		if id, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\n"); err != nil || id == "" {
			t.Fatalf("scheduled duplicate submission %d: %v", i, err)
		}
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 2 {
		t.Fatal("duplicate test messages were not both queued")
	}
	storage.Close()
	config.IgnoreDuplicateIDs = false // Accepted work retains its submission-time policy.
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ?`, time.Now().Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(queued) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled duplicate queue did not drain")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if count := storage.CountTotal(); count != 1 {
		t.Fatalf("duplicate suppression after restart captured %d messages, want 1", count)
	}
	// Other adapters continue to use their existing non-deduplicating policy.
	capture := storage.EmailCapture{Body: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Other adapter\r\nMessage-ID: <scheduled-smtp@example.test>\r\n\r\nSynthetic body")}
	other, err := storage.QueueEmailCaptures(context.Background(), "", "", []storage.EmailCapture{capture}, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), other.ID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for storage.CountTotal() != 2 {
		if time.Now().After(deadline) {
			t.Fatal("a normal queued capture incorrectly inherited SMTP duplicate suppression")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSMTPScheduledDuplicateIsCheckedAtRelease(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	config.IgnoreDuplicateIDs = true
	if id, err := fixture.send(""); err != nil || id == "" {
		t.Fatalf("immediate SMTP capture failed: %v", err)
	}
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	jobID, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\n")
	if err != nil || jobID == "" {
		t.Fatalf("existing duplicate prevented scheduling: %v", err)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 1 || queued[0].ID != jobID {
		t.Fatal("duplicate-sensitive SMTP capture was not queued")
	}
	if err := storage.DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), jobID); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for storage.CountTotal() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("scheduled capture did not recover after the earlier duplicate was deleted")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSMTPScheduledDuplicatesRemainAllowedWhenDisabled(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	for i := 0; i < 2; i++ {
		if id, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\n"); err != nil || id == "" {
			t.Fatalf("scheduled submission %d: %v", i, err)
		}
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ?`, time.Now().Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for {
		queued, err := storage.ListScheduledEmails(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(queued) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("default scheduled SMTP queue did not drain")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if count := storage.CountTotal(); count != 2 {
		t.Fatalf("disabled duplicate suppression captured %d messages, want 2", count)
	}
}

func TestSMTPScheduledQueueFailureAndCredentialRecheck(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	header := "X-Mailgun-Deliver-By: " + due + "\r\n"
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_scheduled_smtp AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '%s'; END`, fixture.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.send(header); !errors.Is(err, serviceauth.ErrUnauthorized) {
		t.Fatalf("in-flight revoked SMTP credential returned %v", err)
	}
	if queued, err := storage.ListScheduledEmails(ctx, fixture.environment); err != nil || len(queued) != 0 {
		t.Fatal("revoked SMTP enqueue was not rolled back")
	}
	if _, err := storage.ActiveServiceToken(ctx, fixture.token.ID); err != nil {
		t.Fatal("rollback did not restore the SMTP credential")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_scheduled_smtp`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_scheduled_smtp BEFORE INSERT ON scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.send(header); err == nil {
		t.Fatal("storage failure was reported as accepted SMTP")
	}
	if queued, err := storage.ListScheduledEmails(ctx, fixture.environment); err != nil || len(queued) != 0 {
		t.Fatal("failed enqueue left scheduled data")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_scheduled_smtp`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < storage.MaxScheduledEmails; i++ {
		_, err := db.Exec(`INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES (?, ?, ?, ?, '', '', 1, '{}', 2)`, fmt.Sprintf("limit-%03d", i), fixture.environment, time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fixture.send(header); err == nil || !strings.HasPrefix(err.Error(), "452 ") {
		t.Fatalf("full queue did not produce a temporary SMTP failure: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails WHERE EnvironmentID = ?`, fixture.environment); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.send(header); err != nil {
		t.Fatalf("SMTP enqueue did not recover: %v", err)
	}
}

func TestSMTPScheduledRejectsRelayAndForwarding(t *testing.T) {
	for _, mode := range []string{"relay-all", "relay-matching", "forward"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, "standalone")
			oldRelayConfig := config.SMTPRelayConfig
			t.Cleanup(func() { config.SMTPRelayConfig = oldRelayConfig })
			config.SMTPRelayConfig = config.SMTPRelayConfigStruct{}
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			port := listener.Addr().(*net.TCPAddr).Port
			switch mode {
			case "relay-all":
				config.SMTPRelayAll = true
				config.SMTPRelayConfig.Host, config.SMTPRelayConfig.Port, config.SMTPRelayConfig.ForwardSMTPErrors = "127.0.0.1", port, true
			case "relay-matching":
				config.SMTPRelayMatchingRegexp = regexp.MustCompile(`@example\.test$`)
				config.SMTPRelayConfig.Host, config.SMTPRelayConfig.Port, config.SMTPRelayConfig.ForwardSMTPErrors = "127.0.0.1", port, true
			case "forward":
				config.SMTPForwardConfig.Host, config.SMTPForwardConfig.Port, config.SMTPForwardConfig.To, config.SMTPForwardConfig.ForwardSMTPErrors = "127.0.0.1", port, "sink@example.test", true
			}
			connected := make(chan bool, 1)
			go func() {
				_ = listener.SetDeadline(time.Now().Add(500 * time.Millisecond))
				connection, err := listener.Accept()
				if err == nil {
					_ = connection.Close()
				}
				connected <- err == nil
			}()
			due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
			if _, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\n"); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("scheduled capture with %s was not rejected: %v", mode, err)
			}
			if <-connected {
				t.Fatal("scheduled capture contacted the configured local relay or forwarder")
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 0 || storage.CountTotal() != 0 {
				t.Fatal("rejected scheduled capture left local data")
			}
			// Unscheduled messages still use the pre-existing relay/forward path.
			go func() {
				_ = listener.SetDeadline(time.Now().Add(time.Second))
				connection, err := listener.Accept()
				if err == nil {
					_ = connection.Close()
				}
				connected <- err == nil
			}()
			if _, err := fixture.send(""); err == nil {
				t.Fatal("synthetic relay disconnection did not reach the existing immediate path")
			}
			if !<-connected {
				t.Fatal("unscheduled SMTP no longer uses the configured relay or forwarder")
			}
		})
	}
}

func TestSMTPScheduledCapturePreservesMessage(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			parts := strings.SplitN(due.Format(time.RFC1123Z), " ", 5)
			header := "X-MAILGUN-DELIVER-BY: " + strings.Join(parts[:4], " ") + "\r\n " + parts[4] + "\r\n" +
				"X-PM-Tag: scheduled-smtp\r\nX-PM-Metadata-Scenario: scheduled-fixture\r\nX-MessagePit-Correlation-ID: scheduled-run\r\n"
			jobID, err := fixture.send(header)
			if err != nil || jobID == "" {
				t.Fatalf("folded SMTP schedule was rejected: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
			if err != nil || len(queued) != 1 || !queued[0].Due.Equal(due) {
				t.Fatal("folded SMTP date was not preserved")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), jobID); err != nil {
				t.Fatal(err)
			}
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(8 * time.Second)
			var messages []storage.MessageSummary
			for {
				if mode == "standalone" {
					messages, err = storage.List(0, 0, 10)
				} else {
					messages, err = storage.ListEnvironmentMessages(fixture.environment, 0, 0, 10)
				}
				if err != nil {
					t.Fatal(err)
				}
				if len(messages) == 1 {
					break
				}
				if len(messages) > 1 || time.Now().After(deadline) {
					t.Fatalf("scheduled SMTP worker produced %d captures", len(messages))
				}
				time.Sleep(50 * time.Millisecond)
			}
			detail, err := storage.ReadMessage(messages[0].ID)
			if err != nil || detail.CaptureMetadata["scenario"] != "scheduled-fixture" || len(detail.Tags) != 1 || detail.Tags[0] != "scheduled-smtp" {
				t.Fatal("scheduled SMTP metadata or tag was lost")
			}
			foundBlind := false
			for _, address := range detail.Bcc {
				if address.Address == "blind@example.test" {
					foundBlind = true
				}
			}
			if !foundBlind {
				t.Fatal("scheduled SMTP envelope Bcc was lost")
			}
			raw, err := storage.GetMessageRaw(messages[0].ID)
			if err != nil || !strings.Contains(strings.ToLower(string(raw)), "x-mailgun-deliver-by:") || !strings.Contains(string(raw), "Synthetic body") {
				t.Fatal("scheduled SMTP message or original date header changed")
			}
			if mode != "standalone" {
				correlated, err := storage.ListCorrelatedRecords(context.Background(), fixture.environment, "scheduled-run")
				if err != nil || len(correlated) != 1 || correlated[0].ID != messages[0].ID {
					t.Fatal("scheduled SMTP correlation was lost")
				}
			}
		})
	}
}
