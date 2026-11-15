package smtpd

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func sendSMTPRecipientVariables(t *testing.T, fixture smtpScheduleFixture, header string, envelope []string) (string, error) {
	t.Helper()
	return saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, smtpRecipientVariableMessage(header), nil, fixture.environment, fixture.token)
}

func smtpRecipientVariableMessage(header string) []byte {
	subject := mime.BEncoding.Encode("utf-8", "مرحبا %recipient.name%")
	text := base64.StdEncoding.EncodeToString([]byte("Hello %recipient.name%; id %recipient.id%"))
	attachment := base64.StdEncoding.EncodeToString([]byte("attachment %recipient.name% \x00\xff"))
	message := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: " + subject +
		"\r\nMessage-ID: <smtp-recipient-variables@example.test>\r\n" + header +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n" +
		"Preamble\r\n--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n" +
		"--inner\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + text +
		"\r\n--inner\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n<p>Hello %recipient.name%</p>\r\n" +
		"--inner--\r\n--outer\r\nContent-Type: text/plain; name=fixture.txt\r\nContent-Disposition: attachment; filename=fixture.txt\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + attachment + "\r\n--outer--\r\nEpilogue\r\n"
	return []byte(message)
}

func smtpRecipientVariablesHeader() string {
	return "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\",\"id\":101,\"unused\":\"aliceprivateunused\"},\r\n" +
		" \"badr@example.test\":{\"name\":\"بدر\",\"id\":202,\"unused\":\"badrprivateunused\"}}\r\n"
}

func TestSMTPRecipientVariablesCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			header := smtpRecipientVariablesHeader() +
				"X-Mailgun-Variables: {\"personal\":\"%recipient.name%\",\"account\":\"%recipient.id%\"}\r\n" +
				"X-SES-MESSAGE-TAGS: recipient_id=%recipient.id%, stage=qa\r\n" +
				"X-PM-Metadata-Team: quality\r\n" +
				"X-SMTPAPI: {\"category\":\"run-%recipient.id%\",\"unique_args\":{\"flow\":\"common\",\"event_id\":\"\\u0025recipient.id\\u0025\"}}\r\n"
			id, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"})
			if err != nil || id == "" {
				t.Fatalf("SMTP recipient-variable capture failed: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("got %d captures, want two individual recipients", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
					t.Fatalf("recipient capture or attachment missing: %v", err)
				}
				name, account, other := "Alice", "101", "badr@example.test"
				if message.To[0].Address == "badr@example.test" {
					name, account, other = "بدر", "202", "alice@example.test"
				}
				if message.Subject != "مرحبا "+name || !strings.Contains(message.Text, "Hello "+name+"; id "+account) || !strings.Contains(message.HTML, "Hello "+name) {
					t.Fatal("subject or MIME content was not personalized")
				}
				want := map[string]string{"personal": name, "account": account, "team": "quality", "flow": "common", "event_id": account, "recipient_id": account, "stage": "qa"}
				if message.CaptureMetadataUnavailable || !reflect.DeepEqual(message.CaptureMetadata, want) {
					t.Fatalf("recipient metadata = %v, want %v", message.CaptureMetadata, want)
				}
				if !slices.Contains(message.Tags, "run-"+account) || message.CaptureTagsUnavailable {
					t.Fatal("recipient event category was not captured as a tag")
				}
				part, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
				if err != nil || !bytes.Equal(part.Content, []byte("attachment %recipient.name% \x00\xff")) {
					t.Fatal("recipient substitution modified the attachment")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || !bytes.Contains(raw, []byte("recipient_id="+account)) || bytes.Contains(bytes.ToLower(raw), []byte("x-mailgun-recipient-variables")) ||
					bytes.Contains(raw, []byte("aliceprivateunused")) || bytes.Contains(raw, []byte("badrprivateunused")) ||
					bytes.Contains(raw, []byte(other)) || !bytes.Contains(raw, []byte("Preamble")) || !bytes.Contains(raw, []byte("Epilogue")) {
					t.Fatal("recipient variables leaked or MIME structure changed")
				}
				var matches []storage.MessageSummary
				if mode == "standalone" {
					matches, _, err = storage.Search(name, "", 0, 0, 10)
				} else {
					matches, _, err = storage.SearchEnvironmentMessages(fixture.environment, name, "", 0, 0, 10)
					otherItems, _, otherErr := storage.SearchEnvironmentMessages(fixture.other, name, "", 0, 0, 10)
					if otherErr != nil || len(otherItems) != 0 {
						t.Fatal("personalized metadata search crossed environments")
					}
				}
				if err != nil || len(matches) != 1 || matches[0].ID != item.ID {
					t.Fatal("personalized capture was not searchable")
				}
			}
		})
	}
}

func TestSMTPRecipientVariablesRejectInvalidBeforeCapture(t *testing.T) {
	cases := map[string]string{
		"malformed":           "X-Mailgun-Recipient-Variables: {bad}\r\n",
		"null":                "X-Mailgun-Recipient-Variables: null\r\n",
		"oversized":           "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"" + strings.Repeat("x", 1<<20) + "\"}}\r\n",
		"unpaired surrogate":  "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"\\ud800\"}}\r\n",
		"duplicate variable":  "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"a\",\"name\":\"b\"}}\r\n",
		"duplicate header":    smtpRecipientVariablesHeader() + smtpRecipientVariablesHeader(),
		"duplicate recipient": "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{},\"alice@EXAMPLE.test\":{}}\r\n",
		"unknown recipient":   "X-Mailgun-Recipient-Variables: {\"elsewhere@example.test\":{\"name\":\"Extra\"}}\r\n",
		"missing value":       "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\"},\"badr@example.test\":{\"name\":\"Badr\"}}\r\n",
		"conflicting routing": smtpRecipientVariablesHeader() + "X-SMTPAPI: {\"to\":[\"alice@example.test\"]}\r\n",
		"conflicting cc":      smtpRecipientVariablesHeader() + "Cc: badr@example.test\r\n",
		"conflicting bcc":     smtpRecipientVariablesHeader() + "Bcc: badr@example.test\r\n",
		"resent recipients":   smtpRecipientVariablesHeader() + "Resent-To: elsewhere@example.test\r\n",
		"subject injection":   "X-Mailgun-Recipient-Variables: {\"alice@example.test\":{\"name\":\"Alice\",\"id\":1},\"badr@example.test\":{\"name\":\"bad\\r\\nBcc: hidden@example.test\",\"id\":2}}\r\n",
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, "open")
			_, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"})
			if err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("invalid recipient-variable request returned %v", err)
			}
			if len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("invalid recipient variables created a capture")
			}
		})
	}
}

func TestSMTPRecipientVariablesRejectRelayAndUnsupportedMIME(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	config.SMTPRelayAll = true
	if _, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), []string{"alice@example.test", "badr@example.test"}); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("personalized relay returned %v", err)
	}
	config.SMTPRelayAll = false
	for _, contentType := range []string{
		"multipart/signed; boundary=unsafe",
		"multipart/encrypted; boundary=unsafe",
		"multipart/mailgun-variables; boundary=unsafe",
	} {
		raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Hello %recipient.name%\r\n" +
			smtpRecipientVariablesHeader() + "Content-Type: " + contentType + "\r\n\r\n--unsafe--\r\n"
		_, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"alice@example.test", "badr@example.test"}, []byte(raw), nil, "", nil)
		if err == nil || !strings.HasPrefix(err.Error(), "550 ") {
			t.Fatalf("unsupported MIME %q returned %v", contentType, err)
		}
	}
	if len(smtpAPIMessages(t, "")) != 0 {
		t.Fatal("rejected relay or MIME request created a capture")
	}
}

func TestSMTPRecipientVariablesSchedulingAndCancellation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"date-header", "unix-header"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				fixture := newSMTPScheduleFixture(t, mode)
				due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
				header := smtpRecipientVariablesHeader()
				if format == "date-header" {
					header += "X-Mailgun-Deliver-By: " + due.Format(time.RFC1123Z) + "\r\n"
				} else {
					header += smtpAPIHeader(t, map[string]any{"send_at": due.Unix()})
				}
				id, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"})
				if err != nil || id == "" || len(smtpAPIMessages(t, fixture.environment)) != 0 {
					t.Fatalf("scheduled recipient batch failed: %v", err)
				}
				queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
				if err != nil || len(queued) != 1 || queued[0].ID != id || queued[0].Count != 2 || !queued[0].Due.Equal(due) {
					t.Fatal("scheduled recipients did not share one pending batch")
				}
				if fixture.other != "" {
					other, err := storage.ListScheduledEmails(context.Background(), fixture.other)
					if err != nil || len(other) != 0 {
						t.Fatal("scheduled recipient batch crossed environments")
					}
				}
				if err := storage.CancelScheduledEmail(smtpAPIActor(fixture), fixture.environment, id); err != nil {
					t.Fatal(err)
				}
				queued, err = storage.ListScheduledEmails(context.Background(), fixture.environment)
				if err != nil || len(queued) != 0 || len(smtpAPIMessages(t, fixture.environment)) != 0 {
					t.Fatal("canceled recipient batch remained pending or was captured")
				}
			})
		}
	}
}

func TestSMTPRecipientVariablesScheduledRelease(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	header := smtpRecipientVariablesHeader() + "X-Mailgun-Variables: {\"personal\":\"%recipient.name%\"}\r\n" +
		smtpAPIHeader(t, map[string]any{"send_at": time.Now().Add(4 * time.Second).Unix(), "unique_args": map[string]string{"scenario": "%recipient.id%"}})
	if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"}); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(12 * time.Second)
	items := smtpAPIMessages(t, fixture.environment)
	for len(items) != 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		items = smtpAPIMessages(t, fixture.environment)
	}
	if len(items) != 2 {
		t.Fatal("scheduled personalized captures did not appear")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || message.CaptureMetadataUnavailable {
			t.Fatal("released personalized capture is unreadable")
		}
		name, id, other := "Alice", "101", "badr@example.test"
		if message.To[0].Address == "badr@example.test" {
			name, id, other = "بدر", "202", "alice@example.test"
		}
		if message.CaptureMetadata["personal"] != name || message.CaptureMetadata["scenario"] != id || message.Subject != "مرحبا "+name {
			t.Fatal("scheduled capture lost its recipient-specific values")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("privateunused")) {
			t.Fatal("scheduled capture leaked another recipient's values")
		}
	}
	queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
	if err != nil || len(queued) != 0 {
		t.Fatal("released recipient batch remains pending")
	}
}

func TestSMTPRecipientVariablesFailureAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_smtp_recipient_variable BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			envelope := []string{"alice@example.test", "badr@example.test"}
			if _, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), envelope); err == nil || len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("second storage failure did not roll back the SMTP batch")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_smtp_recipient_variable`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_smtp_recipient_variable AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, fixture.token.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				header := smtpRecipientVariablesHeader() + "X-Mailgun-Deliver-By: " + time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z) + "\r\n"
				if _, err := sendSMTPRecipientVariables(t, fixture, header, envelope); !errors.Is(err, serviceauth.ErrUnauthorized) {
					t.Fatalf("in-flight revocation returned %v", err)
				}
				queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
				if err != nil || len(queued) != 0 || len(smtpAPIMessages(t, fixture.environment)) != 0 {
					t.Fatal("revocation left a scheduled or immediate capture")
				}
				if _, err := storage.ActiveServiceToken(context.Background(), fixture.token.ID); err != nil {
					t.Fatal("revocation trigger was not rolled back")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_smtp_recipient_variable`); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), envelope); err != nil || len(smtpAPIMessages(t, fixture.environment)) != 2 {
				t.Fatalf("recipient batch did not recover: %v", err)
			}
		})
	}
}

func TestSMTPRecipientVariablesEnvelopePolicyAndEmptyMap(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	oldAllowed, oldLimit := config.SMTPAllowedRecipientsRegexp, config.SMTPMaxRecipients
	t.Cleanup(func() { config.SMTPAllowedRecipientsRegexp, config.SMTPMaxRecipients = oldAllowed, oldLimit })
	config.SMTPAllowedRecipientsRegexp = regexp.MustCompile(`@example\.test$`)
	for _, envelope := range [][]string{
		{"alice@example.test", "alice@example.test"},
		{"alice@example.test", "blocked@elsewhere.test"},
	} {
		if _, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), envelope); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
			t.Fatalf("invalid envelope returned %v", err)
		}
	}
	config.SMTPMaxRecipients = 1
	if _, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), []string{"alice@example.test", "badr@example.test"}); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("recipient limit returned %v", err)
	}
	config.SMTPMaxRecipients = 0
	message := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Static batch\r\nX-Mailgun-Recipient-Variables: {}\r\n\r\nFull %recipient%; email %recipient_email%; name [%recipient_name%]\r\n"
	if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"alice@example.test", "badr@example.test"}, []byte(message), nil, fixture.environment, fixture.token); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatal("empty variable map did not create individual static captures")
	}
	for _, item := range items {
		capture, err := storage.ReadMessage(item.ID)
		if err != nil || len(capture.To) != 1 {
			t.Fatal("static recipient capture was unreadable")
		}
		address := capture.To[0].Address
		want := fmt.Sprintf("Full %s; email %s; name []", (&mail.Address{Address: address}).String(), address)
		if !strings.Contains(capture.Text, want) {
			t.Fatal("SMTP envelope placeholders did not use the selected address")
		}
	}
}

func TestSMTPRecipientVariablesJSONEscaping(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	variables := map[string]map[string]any{
		"alice@example.test": {"name": "Alice", "id": 1, "quote": "quote \" and \\ path"},
		"badr@example.test":  {"name": "Badr", "id": 2, "quote": "other \" and \\ path"},
	}
	encoded, err := json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	header := "X-Mailgun-Recipient-Variables: " + string(encoded) + "\r\n" +
		"X-Mailgun-Variables: {\"quote\":\"%recipient.quote%\"}\r\n" +
		"X-SMTPAPI: {\"unique_args\":{\"event\":\"\\u0025recipient.quote\\u0025\",\"encoded\":\"=?UTF-8?Q?literal?=\"}}\r\n"
	if _, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"}); err != nil {
		t.Fatal(err)
	}
	for _, item := range smtpAPIMessages(t, fixture.environment) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("quoted recipient capture was unreadable")
		}
		want := variables[message.To[0].Address]["quote"].(string)
		if message.CaptureMetadataUnavailable || message.CaptureMetadata["quote"] != want || message.CaptureMetadata["event"] != want || message.CaptureMetadata["encoded"] != "=?UTF-8?Q?literal?=" {
			t.Fatal("quoted JSON values were not preserved")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		var event struct {
			Args map[string]string `json:"unique_args"`
		}
		if json.Unmarshal([]byte(parsed.Header.Get("X-SMTPAPI")), &event) != nil || event.Args["event"] != want || event.Args["encoded"] != "=?UTF-8?Q?literal?=" {
			t.Fatal("personalized event header was not valid JSON")
		}
	}
}

func TestSMTPRecipientVariablesStandaloneDuplicatePolicy(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "standalone")
	config.IgnoreDuplicateIDs = true
	envelope := []string{"alice@example.test", "badr@example.test"}
	if id, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), envelope); err != nil || id == "" {
		t.Fatalf("initial personalized batch failed: %v", err)
	}
	if id, err := sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader(), envelope); err != nil || id != "" {
		t.Fatalf("duplicate personalized batch was not suppressed: %v", err)
	}
	if len(smtpAPIMessages(t, "")) != 2 {
		t.Fatal("duplicate batch changed the capture count")
	}
}

func TestSMTPRecipientVariablesExpandedBatchLimit(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	message := []byte("From: sender@example.test\r\nTo: %recipient%\r\nSubject: Large batch\r\nX-Mailgun-Recipient-Variables: {}\r\n\r\n")
	message = append(message, bytes.Repeat([]byte("x"), 9<<20)...)
	envelope := []string{"one@example.test", "two@example.test", "three@example.test", "four@example.test"}
	if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, message, nil, fixture.environment, fixture.token); err == nil || !strings.HasPrefix(err.Error(), "552 ") {
		t.Fatalf("oversized expanded batch returned %v", err)
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("oversized expanded batch left partial captures")
	}
}
