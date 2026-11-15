package smtpd

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func smtpBatchFixture(t *testing.T, mode string) (smtpScheduleFixture, string) {
	t.Helper()
	f := newSMTPScheduleFixture(t, mode)
	tokenID := ""
	if f.token != nil {
		tokenID = f.token.ID
	}
	batch, err := storage.CreateScheduledEmailBatch(context.Background(), f.environment, tokenID)
	if err != nil {
		t.Fatal(err)
	}
	return f, batch.ID
}

func TestSMTPAPIBatchHeaderValidation(t *testing.T) {
	now := time.Now()
	for _, value := range []string{
		`{"batch_id":"synthetic"}`,
		`{"batch_id":"synthetic","send_at":` + strconv.FormatInt(now.Add(time.Hour).Unix(), 10) + `}`,
		`{"batch_id":"synthetic","to":["one@example.test"],"send_each_at":[1]}`,
	} {
		_, err := parseSMTPAPI(mail.Header{"X-Smtpapi": {value}}, []string{"one@example.test"}, now, false)
		if err != nil {
			t.Fatalf("valid batch header was rejected: %v", err)
		}
	}
	for _, value := range []string{
		`{"batch_id":""}`,
		`{"batch_id":null}`,
		`{"batch_id":1}`,
		`{"batch_id":{}}`,
		`{"batch_id":"` + strings.Repeat("a", 129) + `"}`,
		`{"batch_id":"one","BATCH_ID":"two"}`,
		`{"batch_id":"one","send_at":1,"send_each_at":[1]}`,
	} {
		if _, err := parseSMTPAPI(mail.Header{"X-Smtpapi": {value}}, []string{"one@example.test"}, now, false); err == nil {
			t.Fatalf("invalid batch header was accepted: %s", value)
		}
	}
}

func TestSMTPAPIBatchCaptureAndControls(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f, batch := smtpBatchFixture(t, mode)
			now := time.Now().Unix()
			header := smtpAPIHeader(t, map[string]any{"batch_id": batch, "send_at": now + 3600})
			id, err := sendSMTPAPI(t, f, []string{"recipient@example.test", "blind@example.test"}, header)
			if err != nil || id == "" {
				t.Fatalf("unexpanded batch scheduling: %v", err)
			}
			header = smtpAPIHeader(t, map[string]any{
				"batch_id": batch, "to": []string{"alice@example.test", "badr@example.test"},
				"send_each_at": []int64{now - 1, now + 4000},
			})
			if id, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header); err != nil || id == "" {
				t.Fatalf("mixed recipient batch scheduling: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 2 || queued[0].BatchID != batch || queued[1].BatchID != batch || len(smtpAPIMessages(t, f.environment)) != 1 {
				t.Fatal("scheduled and immediate captures were not associated atomically")
			}
			tokenID := ""
			if f.token != nil {
				tokenID = f.token.ID
			}
			if err := storage.CreateScheduledEmailBatchControl(context.Background(), f.environment, tokenID, batch, "pause"); err != nil {
				t.Fatal(err)
			}
			if _, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": batch})); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("immediate send to paused batch returned %v", err)
			}
			if id, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": batch, "send_at": now + 5000})); err != nil || id == "" {
				t.Fatalf("future send to paused batch returned %v", err)
			}
			queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 3 || len(smtpAPIMessages(t, f.environment)) != 1 {
				t.Fatal("paused batch failed atomic capture checks")
			}
			for _, item := range queued {
				if item.BatchID != batch || item.BatchStatus != "pause" {
					t.Fatal("paused state was not reflected in the queue")
				}
			}
			if err := storage.DeleteScheduledEmailBatchControl(context.Background(), f.environment, tokenID, batch); err != nil {
				t.Fatal(err)
			}
			if id, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": batch})); err != nil || id == "" {
				t.Fatalf("active immediate batch returned %v", err)
			}
		})
	}
}

func TestSMTPAPIBatchPreservesPersonalizationOnRelease(t *testing.T) {
	f, batch := smtpBatchFixture(t, "open")
	now := time.Now().Unix()
	header := smtpAPIHeader(t, map[string]any{
		"batch_id":     batch,
		"to":           []string{"alice@example.test", "badr@example.test"},
		"sub":          map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}},
		"send_each_at": []int64{now - 1, now + 2},
		"unique_args":  map[string]string{"scenario": "synthetic"},
	})
	if id, err := smtpSubstitutionMessage(t, f, []string{"placeholder@example.test"}, header); err != nil || id == "" {
		t.Fatalf("personalized batch was rejected: %v", err)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 1 || queued[0].BatchID != batch || queued[0].Count != 1 {
		t.Fatal("personalized future recipient was not grouped")
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for len(smtpAPIMessages(t, f.environment)) != 2 {
		if time.Now().After(deadline) {
			t.Fatal("personalized future recipient was not released")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, item := range smtpAPIMessages(t, f.environment) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
			t.Fatal("personalized message or attachment missing")
		}
		name, nested, other := "Alice", "one", "badr@example.test"
		if message.To[0].Address == other {
			name, nested, other = "Badr", "two", "alice@example.test"
		}
		if message.Subject != "مرحبا "+name || !strings.Contains(message.Text, "Hello "+name+"; "+nested) || !strings.Contains(message.HTML, "Hello "+name) {
			t.Fatal("personalization changed during batch release")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || strings.Contains(string(raw), other) || strings.Contains(string(raw), "placeholder@example.test") || strings.Contains(string(raw), `"send_each_at"`) || strings.Contains(string(raw), `"sub"`) {
			t.Fatal("batch capture exposed recipient routing data")
		}
		attachment, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
		if err != nil || string(attachment.Content) != "attachment -name- \x00\xff" {
			t.Fatal("batch capture modified attachment bytes")
		}
	}
}

func TestSMTPAPIBatchDateHeaderAndDuplicateValidation(t *testing.T) {
	f, batch := smtpBatchFixture(t, "standalone")
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	header := smtpAPIHeader(t, map[string]any{"batch_id": batch}) + "X-Mailgun-Deliver-By: " + due + "\r\n"
	if id, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, header); err != nil || id == "" {
		t.Fatalf("batch with a local date header failed: %v", err)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), "")
	if err != nil || len(queued) != 1 || queued[0].BatchID != batch {
		t.Fatal("date-header capture did not enter the batch")
	}
	config.IgnoreDuplicateIDs = true
	if id, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": batch})); err != nil || id == "" {
		t.Fatalf("initial duplicate-policy capture failed: %v", err)
	}
	if id, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": "unknown"})); err == nil || !strings.HasPrefix(err.Error(), "550 ") || id != "" {
		t.Fatalf("invalid ID was hidden by duplicate shortcut: id=%q err=%v", id, err)
	}
	if len(smtpAPIMessages(t, "")) != 1 {
		t.Fatal("invalid duplicate request created a capture")
	}
}

func TestSMTPAPIBatchScopeAndExpiry(t *testing.T) {
	f, batch := smtpBatchFixture(t, "local")
	otherToken, _, err := storage.IssueServiceToken(context.Background(), f.other, "Other SMTP writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := storage.CreateScheduledEmailBatch(context.Background(), f.other, otherToken.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"unknown", other.ID} {
		if _, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": id, "send_at": time.Now().Add(time.Hour).Unix()})); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
			t.Fatalf("invalid scoped batch was accepted: %v", err)
		}
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_email_batches SET Created = ?, Expires = ? WHERE ID = ?`, time.Now().Add(-12*24*time.Hour).UnixMilli(), time.Now().Add(-time.Hour).UnixMilli(), batch); err != nil {
		t.Fatal(err)
	}
	if _, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": batch})); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("expired batch was accepted: %v", err)
	}
	if len(smtpAPIMessages(t, f.environment)) != 0 {
		t.Fatal("invalid scoped batch created a capture")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
		t.Fatal("invalid scoped batch queued work")
	}
	active, err := storage.CreateScheduledEmailBatch(context.Background(), f.environment, f.token.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.RevokeServiceToken(context.Background(), f.environment, f.token.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": active.ID, "send_at": time.Now().Add(time.Hour).Unix()})); !errors.Is(err, serviceauth.ErrUnauthorized) {
		t.Fatalf("revoked SMTP writer returned %v", err)
	}
}

func TestSMTPAPIBatchSuppressionAndBypass(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := suppressionFixture(t, mode)
			tokenID := ""
			if f.token != nil {
				tokenID = f.token.ID
			}
			batch, err := storage.CreateScheduledEmailBatch(context.Background(), f.environment, tokenID)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().Unix()
			fields := map[string]any{
				"batch_id": batch.ID, "to": []string{"alice@example.test", "badr@example.test"},
				"send_each_at": []int64{now - 1, now + 3600},
			}
			_, err = sendSMTPAPI(t, f, []string{"placeholder@example.test"}, smtpAPIHeader(t, fields))
			assertSMTPReject(t, err)
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 || len(smtpAPIMessages(t, f.environment)) != 0 {
				t.Fatal("suppression created a partial batch")
			}
			fields["filters"] = map[string]any{"bypass_list_management": map[string]any{"settings": map[string]any{"enable": 1}}}
			if id, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, smtpAPIHeader(t, fields)); err != nil || id == "" {
				t.Fatalf("explicit suppression bypass failed: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || queued[0].BatchID != batch.ID || len(smtpAPIMessages(t, f.environment)) != 1 {
				t.Fatal("suppression bypass did not accept the mixed batch atomically")
			}
		})
	}
}

func TestSMTPAPIBatchRejectsRelayAndForwarding(t *testing.T) {
	for _, mode := range []string{"relay-all", "relay-matching", "forward"} {
		t.Run(mode, func(t *testing.T) {
			f, batch := smtpBatchFixture(t, "standalone")
			oldRelayConfig := config.SMTPRelayConfig
			t.Cleanup(func() { config.SMTPRelayConfig = oldRelayConfig })
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			port := listener.Addr().(*net.TCPAddr).Port
			switch mode {
			case "relay-all":
				config.SMTPRelayAll = true
				config.SMTPRelayConfig.Host, config.SMTPRelayConfig.Port = "127.0.0.1", port
			case "relay-matching":
				config.SMTPRelayMatchingRegexp = regexp.MustCompile(`@example\.test$`)
				config.SMTPRelayConfig.Host, config.SMTPRelayConfig.Port = "127.0.0.1", port
			case "forward":
				config.SMTPForwardConfig.Host, config.SMTPForwardConfig.Port, config.SMTPForwardConfig.To = "127.0.0.1", port, "sink@example.test"
			}
			if _, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, smtpAPIHeader(t, map[string]any{"batch_id": batch})); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("batch with %s was not rejected: %v", mode, err)
			}
			_ = listener.SetDeadline(time.Now().Add(250 * time.Millisecond))
			if connection, err := listener.Accept(); err == nil {
				_ = connection.Close()
				t.Fatal("rejected batch contacted an external delivery path")
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), ""); err != nil || len(queued) != 0 || storage.CountTotal() != 0 {
				t.Fatal("rejected relay batch left local data")
			}
		})
	}
}
