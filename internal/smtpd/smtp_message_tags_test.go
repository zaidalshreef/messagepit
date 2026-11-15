package smtpd

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPMessageTagsMetadataModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			header := "X-SES-MESSAGE-TAGS: campaign=smtptagmarker,\r\n stage=qa\r\n" +
				"X-Mailgun-Variables: {\"other\":\"existing\"}\r\n" +
				"X-PM-Metadata-Team: quality\r\n" +
				smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"event": "created"}})
			id, err := fixture.send(header)
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			want := map[string]string{"campaign": "smtptagmarker", "stage": "qa", "other": "existing", "team": "quality", "event": "created"}
			if err != nil || message.CaptureMetadataUnavailable || !reflect.DeepEqual(message.CaptureMetadata, want) {
				t.Fatalf("SMTP metadata = %v, unavailable %v, error %v", message.CaptureMetadata, message.CaptureMetadataUnavailable, err)
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !bytes.Contains(raw, []byte("X-SES-MESSAGE-TAGS:")) {
				t.Fatal("captured MIME lost its original message-tag header")
			}
			var found []storage.MessageSummary
			if fixture.environment == "" {
				found, _, err = storage.Search("smtptagmarker", "", 0, 0, 10)
			} else {
				found, _, err = storage.SearchEnvironmentMessages(fixture.environment, "smtptagmarker", "", 0, 0, 10)
				other, _, otherErr := storage.SearchEnvironmentMessages(fixture.other, "smtptagmarker", "", 0, 0, 10)
				if otherErr != nil || len(other) != 0 {
					t.Fatal("message-tag metadata crossed environments")
				}
			}
			if err != nil || len(found) != 1 || found[0].ID != id {
				t.Fatal("message-tag metadata was not searchable")
			}
			if mode == "local" {
				if err := storage.RevokeServiceToken(context.Background(), fixture.environment, fixture.token.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := fixture.send("X-SES-MESSAGE-TAGS: campaign=revoked\r\n"); err == nil {
					t.Fatal("revoked SMTP credential created a capture")
				}
			}
		})
	}
}

func TestSMTPMessageTagsMetadataUnavailable(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	for _, tc := range []struct{ name, header string }{
		{"missing value", "X-SES-MESSAGE-TAGS: broken\r\n"},
		{"duplicate tag", "X-SES-MESSAGE-TAGS: item=one, item=two\r\n"},
		{"duplicate header", "X-SES-MESSAGE-TAGS: item=one\r\nX-SES-MESSAGE-TAGS: item=two\r\n"},
		{"metadata collision", "X-PM-Metadata-Team: quality\r\nX-SES-MESSAGE-TAGS: team=other\r\n"},
		{"variable collision", "X-Mailgun-Variables: {\"item\":\"old\"}\r\nX-SES-MESSAGE-TAGS: item=new\r\n"},
		{"event collision", "X-SES-MESSAGE-TAGS: item=new\r\n" + smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"item": "old"}})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, err := fixture.send(tc.header)
			if err != nil {
				t.Fatalf("otherwise valid message was rejected: %v", err)
			}
			message, err := storage.ReadMessage(id)
			if err != nil || !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
				t.Fatal("ambiguous message tags were shown as complete metadata")
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !bytes.Contains(raw, []byte("X-SES-MESSAGE-TAGS:")) {
				t.Fatal("unavailable message tags were removed from the captured MIME")
			}
		})
	}
}

func TestSMTPMessageTagsPersonalizedTaint(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			header := "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\",\"id\":\"one\"},\"badr@example.test\":{\"name\":\"Badr\",\"id\":\"two,forged=bad\"}}\r\n" +
				"X-SES-MESSAGE-TAGS: recipient_id=%recipient.id%\r\nX-PM-Metadata-Team: quality\r\n"
			if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"}); err != nil {
				t.Fatal(err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("expected two captures, got %d", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("recipient capture missing")
				}
				if message.To[0].Address == "alice@example.test" {
					want := map[string]string{"recipient_id": "one", "team": "quality"}
					if message.CaptureMetadataUnavailable || !reflect.DeepEqual(message.CaptureMetadata, want) {
						t.Fatal("safe recipient lost its metadata")
					}
				} else if message.To[0].Address == "badr@example.test" {
					if !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
						t.Fatal("recipient substitution created forged message-tag metadata")
					}
				} else {
					t.Fatal("unexpected recipient")
				}
			}
		})
	}
}

func TestSMTPMessageTagsOverTCP(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	writer, secret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "message-tag writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler,
		AuthHandler: authHandler, AuthIdentity: scopedSMTPIdentity, AuthRequired: true, AuthMechs: map[string]bool{"PLAIN": true}}
	client := newSizeSMTPClient(t, server)
	authExchange(t, client, "PLAIN", "mpt_"+writer.ID, secret, 235)
	pipelineCommands(t, client.conn, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<recipient@example.test>\r\nDATA\r\n", 250, 250, 354)
	pipelineCommands(t, client.conn, "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic SMTP\r\nX-SES-MESSAGE-TAGS: case=wiretest\r\n\r\nSynthetic body\r\n.\r\n", 250)
	if err := storage.RevokeServiceToken(context.Background(), fixture.environment, writer.ID); err != nil {
		t.Fatal(err)
	}
	pipelineCommands(t, client.conn, "MAIL FROM:<sender@example.test>\r\nRCPT TO:<recipient@example.test>\r\nDATA\r\n", 250, 250, 354)
	pipelineCommands(t, client.conn, "From: sender@example.test\r\nTo: recipient@example.test\r\nX-SES-MESSAGE-TAGS: case=revoked\r\n\r\nSynthetic body\r\n.\r\n", 451)
	client.command("QUIT", 221)
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 1 || len(smtpAPIMessages(t, fixture.other)) != 0 {
		t.Fatal("SMTP socket capture crossed scope or accepted a revoked token")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || message.CaptureMetadataUnavailable || message.CaptureMetadata["case"] != "wiretest" {
		t.Fatal("SMTP socket message tags were not captured")
	}
}

func TestSMTPMessageTagsExpandedBatchBudget(t *testing.T) {
	addresses := []string{"one@example.test", "two@example.test", "three@example.test", "four@example.test"}
	header := "X-SES-MESSAGE-TAGS: campaign=" + strings.Repeat("a", 240) + "\r\n" + smtpAPIHeader(t, map[string]any{"to": addresses})
	raw := []byte("From: sender@example.test\r\nTo: original@example.test\r\nSubject: Synthetic\r\n" + header + "\r\n")
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	options, err := parseSMTPAPI(message.Header, []string{"original@example.test"}, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	small, err := smtpAPIRecipientCaptures(raw, message.Header, options, "")
	if err != nil || len(small) != len(addresses) {
		t.Fatalf("small baseline batch: %v", err)
	}
	baseline := 0
	for _, item := range small {
		item.Capture.CaptureMetadata, item.Capture.CaptureMetadataUnavailable = nil, false
		baseline += storage.EmailCaptureWeight(item.Capture)
	}
	padding := (storage.MaxEmailBatchBytes - baseline - 64) / len(addresses)
	raw = append(raw, bytes.Repeat([]byte("x"), padding)...)
	message, err = mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	large, err := smtpAPIRecipientCaptures(raw, message.Header, options, "")
	if err != nil || len(large) != len(addresses) {
		t.Fatalf("optional metadata rejected an otherwise valid expanded batch: %v", err)
	}
	total := 0
	for _, item := range large {
		total += storage.EmailCaptureWeight(item.Capture)
		if !item.Capture.CaptureMetadataUnavailable || len(item.Capture.CaptureMetadata) != 0 {
			t.Fatal("bounded batch exposed incomplete derived metadata")
		}
		if !bytes.Contains(item.Capture.Body, []byte("X-SES-MESSAGE-TAGS:")) {
			t.Fatal("bounded fallback lost the original MIME header")
		}
	}
	if total > storage.MaxEmailBatchBytes {
		t.Fatal("fallback exceeded the expanded batch limit")
	}
}

func TestSMTPMessageTagsPersonalizedBatchBudget(t *testing.T) {
	recipients := []string{"one@example.test", "two@example.test", "three@example.test", "four@example.test"}
	header := "X-Mailgun-Recipient-Variables: {\"one@example.test\":{\"name\":\"One\",\"id\":1},\"two@example.test\":{\"name\":\"Two\",\"id\":2},\"three@example.test\":{\"name\":\"Three\",\"id\":3},\"four@example.test\":{\"name\":\"Four\",\"id\":4}}\r\n" +
		"X-SES-MESSAGE-TAGS: campaign=" + strings.Repeat("a", 240) + "\r\n"
	raw := smtpRecipientVariableMessage(header)
	small, err := smtpVariableRecipientCaptures("", raw, recipients, time.Time{}, nil)
	if err != nil || len(small) != len(recipients) {
		t.Fatalf("small personalized baseline: %v", err)
	}
	baseline := 0
	for _, item := range small {
		item.Capture.CaptureMetadata, item.Capture.CaptureMetadataUnavailable = nil, false
		baseline += storage.EmailCaptureWeight(item.Capture)
	}
	// The personalized renderer temporarily retains the recipient-variable
	// header before removing it; keep enough room for that intermediate form.
	padding := (storage.MaxEmailBatchBytes - baseline - 1024) / len(recipients)
	raw = append(raw, bytes.Repeat([]byte("x"), padding)...)
	withoutTags := bytes.Replace(raw, []byte("X-SES-MESSAGE-TAGS:"), []byte("X-ALT-MESSAGE-TAGS:"), 1)
	if prior, err := smtpVariableRecipientCaptures("", withoutTags, recipients, time.Time{}, nil); err != nil || len(prior) != len(recipients) {
		t.Fatalf("same-sized batch without interpreted tags must be accepted: %v", err)
	}
	large, err := smtpVariableRecipientCaptures("", raw, recipients, time.Time{}, nil)
	if err != nil || len(large) != len(recipients) {
		t.Fatalf("optional metadata rejected an otherwise valid personalized batch: %v", err)
	}
	total, unavailable := 0, 0
	for _, item := range large {
		total += storage.EmailCaptureWeight(item.Capture)
		if item.Capture.CaptureMetadataUnavailable {
			unavailable++
			if len(item.Capture.CaptureMetadata) != 0 {
				t.Fatal("bounded personalized batch exposed incomplete derived metadata")
			}
		} else if item.Capture.CaptureMetadata["campaign"] != strings.Repeat("a", 240) {
			t.Fatal("available personalized metadata changed")
		}
	}
	if total > storage.MaxEmailBatchBytes || unavailable == 0 {
		t.Fatal("personalized batch did not honor the fallback budget")
	}
}

func TestSMTPMessageTagsScheduledSingleBudget(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	raw := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Deliver-By: %s\r\nX-ALT-MESSAGE-TAGS: campaign=%s\r\n\r\nSynthetic\r\n", due, strings.Repeat("a", 240)))
	send := func(body []byte) (string, error) {
		return saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, body, nil, fixture.environment, fixture.token)
	}
	id, err := send(raw)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queuedCapture := func(id string) storage.EmailCapture {
		t.Helper()
		var encoded string
		if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, id).Scan(&encoded); err != nil {
			t.Fatal(err)
		}
		var payload struct{ Captures []storage.EmailCapture }
		if err := json.Unmarshal([]byte(encoded), &payload); err != nil || len(payload.Captures) != 1 {
			t.Fatal("scheduled capture payload missing")
		}
		return payload.Captures[0]
	}
	baseline := storage.EmailCaptureWeight(queuedCapture(id))
	padding := storage.MaxEmailBatchBytes - baseline - 64
	large := append(raw, bytes.Repeat([]byte("x"), padding)...)
	if _, err := send(large); err != nil {
		t.Fatalf("same-sized scheduled message without interpreted tags failed: %v", err)
	}
	tagged := bytes.Replace(large, []byte("X-ALT-MESSAGE-TAGS:"), []byte("X-SES-MESSAGE-TAGS:"), 1)
	id, err = send(tagged)
	if err != nil {
		t.Fatalf("optional tags rejected a previously valid scheduled message: %v", err)
	}
	capture := queuedCapture(id)
	if !capture.CaptureMetadataUnavailable || len(capture.CaptureMetadata) != 0 || storage.EmailCaptureWeight(capture) > storage.MaxEmailBatchBytes {
		t.Fatal("scheduled metadata did not fall back within the existing limit")
	}
}
