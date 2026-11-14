package smtpd

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func smtpSubstitutionMessage(t *testing.T, fixture smtpScheduleFixture, envelope []string, header string) (string, error) {
	t.Helper()
	attachment := base64.StdEncoding.EncodeToString([]byte("attachment -name- \x00\xff"))
	plain := base64.StdEncoding.EncodeToString([]byte("Hello -name-; -nested-"))
	subject := mime.BEncoding.Encode("utf-8", "مرحبا -name-")
	message := fmt.Sprintf("From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: %s\r\nMessage-ID: <substitutions@example.test>\r\n%sMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\nPreamble\r\n--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n--inner\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--inner\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n<p>Hello -name-</p>\r\n--inner--\r\n--outer\r\nContent-Type: text/plain; name=fixture.txt\r\nContent-Disposition: attachment; filename=fixture.txt\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--outer--\r\nEpilogue\r\n", subject, header, plain, attachment)
	return saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, []byte(message), nil, fixture.environment, fixture.token)
}

func TestSMTPAPISubstitutionsPreserveMIMEAndPrivacy(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			if mode == "standalone" {
				config.IgnoreDuplicateIDs = true
			}
			header := smtpAPIHeader(t, map[string]any{
				"to":          []string{"alice@example.test", "badr@example.test"},
				"sub":         map[string][]string{"-name-": {"Alice", "بدر"}, "-nested-": {"-name-", "finished"}, "-id-": {`A"1`, "B2"}},
				"unique_args": map[string]string{"client": "value:-id-"}, "category": "substitution-test",
			})
			id, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header)
			if err != nil || id == "" {
				t.Fatalf("personalized SMTP submission failed: %v", err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("expected two personalized captures, got %d", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || len(message.Attachments) != 1 {
					t.Fatalf("message data or attachment missing: %v", err)
				}
				name, nested, other, arg := "Alice", "-name-", "badr@example.test", `value:A"1`
				if message.To[0].Address == "badr@example.test" {
					name, nested, other, arg = "بدر", "finished", "alice@example.test", "value:B2"
				}
				if message.Subject != "مرحبا "+name || !strings.Contains(message.Text, "Hello "+name+"; "+nested) || !strings.Contains(message.HTML, "Hello "+name) {
					t.Fatal("subject, body or one-pass replacement was incorrect")
				}
				attachment, err := storage.GetAttachmentPart(item.ID, message.Attachments[0].PartID)
				if err != nil || !bytes.Equal(attachment.Content, []byte("attachment -name- \x00\xff")) {
					t.Fatal("attachment bytes were personalized or lost")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte(other)) || bytes.Contains(raw, []byte("placeholder@example.test")) || bytes.Contains(raw, []byte(`"sub"`)) || !bytes.Contains(raw, []byte("Preamble")) || !bytes.Contains(raw, []byte("Epilogue")) {
					t.Fatal("recipient variables leaked or MIME structure changed")
				}
				parsed, err := mail.ReadMessage(bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				categories, args := mailevents.ParseSMTPAPI(parsed.Header.Get("X-SMTPAPI"))
				if len(categories) != 1 || categories[0] != "substitution-test" || args["client"] != arg {
					t.Fatal("recipient event argument was not safely personalized")
				}
			}
			if fixture.other != "" {
				other, err := storage.ListEnvironmentMessages(fixture.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("personalized SMTP crossed environments")
				}
			}
		})
	}
}

func TestSMTPAPISubstitutionsUseEnvelopeWhenToAbsent(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{"sub": map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}}})
	if id, err := smtpSubstitutionMessage(t, fixture, []string{"alice@example.test", "badr@example.test"}, header); err != nil || id == "" {
		t.Fatalf("envelope-only substitution failed: %v", err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("substitution-only header created %d captures instead of two", len(items))
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 0 {
		t.Fatal("immediate substitutions incorrectly entered the queue")
	}
}

func TestSMTPAPISubstitutionsRejectInvalidBeforeCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			many := make(map[string][]string, 551)
			for i := 0; i < 551; i++ {
				many[fmt.Sprintf("tag-%03d", i)] = []string{"one", "two"}
			}
			for name, header := range map[string]string{
				"null substitutions":  smtpAPIHeader(t, map[string]any{"sub": nil}),
				"array substitutions": smtpAPIHeader(t, map[string]any{"sub": []string{"one"}}),
				"empty key":           smtpAPIHeader(t, map[string]any{"sub": map[string][]string{"": {"one", "two"}}}),
				"wrong count":         smtpAPIHeader(t, map[string]any{"sub": map[string][]string{"-name-": {"one"}}}),
				"null array":          "X-SMTPAPI: {\"sub\":{\"-name-\":null}}\r\n",
				"null value":          "X-SMTPAPI: {\"sub\":{\"-name-\":[\"Alice\",null]}}\r\n",
				"numeric value":       "X-SMTPAPI: {\"sub\":{\"-name-\":[\"Alice\",1]}}\r\n",
				"duplicate tag":       "X-SMTPAPI: {\"sub\":{\"-name-\":[\"a\",\"b\"],\"-name-\":[\"c\",\"d\"]}}\r\n",
				"many tags":           smtpAPIHeader(t, map[string]any{"sub": many}),
				"invalid unique args": smtpAPIHeader(t, map[string]any{
					"sub": map[string][]string{"-name-": {"one", "two"}}, "unique_args": map[string]any{"bad": 1},
				}),
				"second subject injection": smtpAPIHeader(t, map[string]any{"sub": map[string][]string{"-name-": {"Alice", "bad\r\nBcc: hidden@example.test"}}}),
			} {
				t.Run(name, func(t *testing.T) {
					_, err := smtpSubstitutionMessage(t, fixture, []string{"one@example.test", "two@example.test"}, header)
					if err == nil || !strings.HasPrefix(err.Error(), "550 ") {
						t.Fatalf("invalid substitution returned %v", err)
					}
				})
			}
			if len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("invalid request partially captured an email")
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 0 {
				t.Fatal("invalid request partially queued an email")
			}
		})
	}
}

func TestSMTPAPISubstitutionsRespectRecipientPolicy(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	oldAllowed := config.SMTPAllowedRecipientsRegexp
	defer func() { config.SMTPAllowedRecipientsRegexp = oldAllowed }()
	config.SMTPAllowedRecipientsRegexp = regexp.MustCompile(`@example\.test$`)
	header := smtpAPIHeader(t, map[string]any{
		"to": []string{"one@example.test", "blocked@elsewhere.test"}, "sub": map[string][]string{"-name-": {"one", "two"}},
	})
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("disallowed substituted recipient returned %v", err)
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("disallowed recipient was captured")
	}
}

func TestSMTPAPISubstitutionsRejectUnsupportedMIME(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{"sub": map[string][]string{"-name-": {"Alice"}}})
	for name, content := range map[string]string{
		"signed":           "Content-Type: multipart/signed; boundary=signed\r\n\r\n--signed--\r\n",
		"invalid charset":  "Content-Type: text/plain; charset=x-not-a-charset\r\n\r\nHello -name-",
		"invalid encoding": "Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n!!!!",
		"ambiguous part":   "Content-Type: text/plain\r\nContent-Type: text/html\r\n\r\nHello -name-",
	} {
		t.Run(name, func(t *testing.T) {
			body := "From: sender@example.test\r\nTo: one@example.test\r\nSubject: Hello -name-\r\n" + header + content
			if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"one@example.test"}, []byte(body), nil, fixture.environment, fixture.token); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("unsupported MIME returned %v", err)
			}
		})
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("unsupported personalized MIME was captured")
	}
}

func TestSMTPAPISubstitutionsMixedScheduleAndCancellation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			if mode == "standalone" {
				config.IgnoreDuplicateIDs = true
			}
			now := time.Now().Unix()
			header := smtpAPIHeader(t, map[string]any{
				"to":           []string{"alice@example.test", "badr@example.test", "carol@example.test"},
				"sub":          map[string][]string{"-name-": {"Alice", "Badr", "Carol"}, "-nested-": {"one", "two", "three"}},
				"send_each_at": []int64{now - 1, now + 4, now + 300},
			})
			id, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header)
			if err != nil || id == "" || len(smtpAPIMessages(t, fixture.environment)) != 1 {
				t.Fatalf("mixed personalized request failed: %v", err)
			}
			if mode == "standalone" {
				if duplicate, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil || duplicate != "" {
					t.Fatalf("standalone duplicate transaction was not suppressed: %v", err)
				}
			}
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(12 * time.Second)
			for {
				queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
				if err != nil {
					t.Fatal(err)
				}
				if len(queued) == 1 && queued[0].Count == 1 && len(smtpAPIMessages(t, fixture.environment)) == 2 {
					if err := storage.CancelScheduledEmail(smtpAPIActor(fixture), fixture.environment, id); err != nil {
						t.Fatal(err)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("personalized pending batch did not advance")
				}
				time.Sleep(50 * time.Millisecond)
			}
			for _, item := range smtpAPIMessages(t, fixture.environment) {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || strings.Contains(message.Text, "Carol") || strings.Contains(message.Subject, "Carol") {
					t.Fatal("canceled personalized recipient was captured")
				}
				if message.To[0].Address == "badr@example.test" && (!strings.Contains(message.Text, "Badr") || !strings.Contains(message.Subject, "Badr")) {
					t.Fatal("delayed recipient lost its submitted substitution values")
				}
			}
		})
	}
}

func TestSMTPAPISubstitutionsCharsetAndOverlap(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{"sub": map[string][]string{
		"-n-": {"short"}, "-n-extra-": {"long"}, "-nested-": {"-n-"},
	}})
	raw := "From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: -n-extra- -n-\r\n" + header +
		"Content-Type: text/plain; charset=iso-8859-1\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nCaf=E9 -n-extra- -nested-"
	if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"one@example.test"}, []byte(raw), nil, fixture.environment, fixture.token); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 1 {
		t.Fatal("charset fixture did not capture one message")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || message.Subject != "long short" || !strings.Contains(message.Text, "Café long -n-") {
		t.Fatal("charset decoding or deterministic one-pass replacements failed")
	}
}

func TestSMTPAPISubstitutionsLimitExpandedBatch(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{
		"sub":          map[string][]string{"-name-": {"Alice", strings.Repeat("z", 500)}},
		"send_each_at": []int64{0, time.Now().Add(time.Hour).Unix()},
	})
	raw := "From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: Batch\r\n" + header +
		"Content-Type: text/plain; charset=utf-8\r\n\r\n" + strings.Repeat("-name-", 140000)
	if _, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"one@example.test", "two@example.test"}, []byte(raw), nil, fixture.environment, fixture.token); err == nil || !strings.HasPrefix(err.Error(), "552 ") {
		t.Fatalf("oversized expanded content returned %v", err)
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("oversized later recipient left an earlier capture")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 0 {
		t.Fatal("oversized later recipient left queued work")
	}
}

func TestSMTPAPISubstitutionsLimitRenderedEventHeader(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{
		"sub":         map[string][]string{"-id-": {strings.Repeat("x", 200)}},
		"unique_args": map[string]string{"flow": strings.Repeat("-id-", 200)},
	})
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"one@example.test"}, header); err == nil || !strings.HasPrefix(err.Error(), "552 ") {
		t.Fatalf("oversized personalized event header returned %v", err)
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 0 {
		t.Fatal("oversized personalized event header was captured")
	}
}

func TestSMTPAPISubstitutionsEventHeaderBoundary(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	const suffix = `{"unique_args":{"flow":""}}`
	want := maxSMTPAPIHeaderBytes - len(suffix)
	replacement := strings.Repeat("x", 100)
	makeHeader := func(extra int) string {
		flow := strings.Repeat("-id-", want/100) + strings.Repeat("x", want%100+extra)
		return smtpAPIHeader(t, map[string]any{"sub": map[string][]string{"-id-": {replacement}}, "unique_args": map[string]string{"flow": flow}})
	}
	id, err := smtpSubstitutionMessage(t, fixture, []string{"one@example.test"}, makeHeader(0))
	if err != nil || id == "" {
		t.Fatalf("event header at the limit was rejected: %v", err)
	}
	raw, err := storage.GetMessageRaw(id)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || len(parsed.Header.Get("X-SMTPAPI")) != maxSMTPAPIHeaderBytes {
		t.Fatal("event header at the limit was not retained")
	}
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"one@example.test"}, makeHeader(1)); err == nil || !strings.HasPrefix(err.Error(), "552 ") {
		t.Fatalf("event header above the limit returned %v", err)
	}
	if len(smtpAPIMessages(t, fixture.environment)) != 1 {
		t.Fatal("over-limit event header created another capture")
	}
}

func TestSMTPAPISubstitutionsStorageFailureAndRevocation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			header := smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "two@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}}, "unique_args": map[string]string{"recipient": "-name-"}})
			if _, err := db.Exec(`CREATE TRIGGER reject_second_smtp_substitution BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err == nil || len(smtpAPIMessages(t, fixture.environment)) != 0 {
				t.Fatal("storage failure did not roll back the complete batch")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_second_smtp_substitution`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				mixed := smtpAPIHeader(t, map[string]any{
					"to": []string{"one@example.test", "two@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}}, "unique_args": map[string]string{"recipient": "-name-"},
					"send_each_at": []int64{0, time.Now().Add(time.Hour).Unix()},
				})
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_smtp_substitution AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, fixture.token.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, mixed); !errors.Is(err, serviceauth.ErrUnauthorized) {
					t.Fatalf("in-flight revocation returned %v", err)
				}
				if len(smtpAPIMessages(t, fixture.environment)) != 0 {
					t.Fatal("in-flight revocation left an immediate capture")
				}
				if queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment); err != nil || len(queued) != 0 {
					t.Fatal("in-flight revocation left queued work")
				}
				if _, err := storage.ActiveServiceToken(context.Background(), fixture.token.ID); err != nil {
					t.Fatal("rollback did not restore the credential")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_smtp_substitution`); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil || len(smtpAPIMessages(t, fixture.environment)) != 2 {
				t.Fatalf("SMTP substitutions did not recover after failure: %v", err)
			}
			for _, item := range smtpAPIMessages(t, fixture.environment) {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("recovered capture could not be read")
				}
				want := "Alice"
				if message.To[0].Address == "two@example.test" {
					want = "Badr"
				}
				if message.CaptureMetadataUnavailable || message.CaptureMetadata["recipient"] != want {
					t.Fatal("recipient metadata did not recover with the batch")
				}
			}
		})
	}
}
