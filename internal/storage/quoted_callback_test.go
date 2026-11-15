package storage

import (
	"context"
	"fmt"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestQuotedCallbackValidation(t *testing.T) {
	for _, tc := range []struct {
		input string
		valid bool
	}{
		{`"User@tag"@example.test`, true}, {`"User Name"@example.test`, true},
		{"User@tag@example.test", false}, {"User Name@example.test", false},
		{`"User"@example.test`, false}, {"<user@example.test>", false},
		{"user@example.test\r\nBcc: other@example.test", false}, {"not-an-address", false},
	} {
		got, err := emailCallbackRecipients(Metadata{}, []string{tc.input}, nil)
		if (err == nil) != tc.valid || tc.valid && !reflect.DeepEqual(got, []string{tc.input}) {
			t.Errorf("explicit %q: got %q err=%v", tc.input, got, err)
		}
	}
	metadata := Metadata{To: []*mail.Address{{Address: "User@tag@example.test"}}}
	got, err := emailCallbackRecipients(metadata, nil, []byte("To: \"User@tag\"@example.test\r\n\r\n"))
	if err != nil || !reflect.DeepEqual(got, []string{`"User@tag"@example.test`}) {
		t.Fatalf("header-proved address: %q, %v", got, err)
	}
	for _, headers := range [][]byte{nil, []byte("To: User@tag@example.test\r\n\r\n"), []byte("To: \"different@tag\"@example.test\r\n\r\n"), []byte("To: first@example.test\r\nTo: \"different@tag\"@example.test\r\n\r\n")} {
		if _, err := emailCallbackRecipients(metadata, nil, headers); err == nil {
			t.Fatalf("unproved decoded value accepted with %q", headers)
		}
	}
}

func TestQuotedCallbackScheduledRecovery(t *testing.T) {
	for _, kind := range []string{"batch", "timed", "smtp-timed"} {
		t.Run(kind, func(t *testing.T) {
			emailCallbackWorkspace(t)
			ctx := context.Background()
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: first@example.test\r\nSubject: Synthetic\r\n\r\nBody"), CallbackRecipients: []string{`"User Name@tag"@example.test`, "legacy@example.test"}}
			queueEmailCallbackTestCapture(t, kind, capture, due)
			if _, err := db.Exec(`CREATE TRIGGER reject_quoted_callback BEFORE INSERT ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(ctx, due); err == nil {
				t.Fatal("expected insertion failure")
			}
			if items, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10); err != nil || len(items) != 0 {
				t.Fatal("failed release stored a capture")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_quoted_callback`); err != nil {
				t.Fatal(err)
			}
			if err := processScheduledEmails(ctx, due.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient IN (?, ?)`, `"User Name@tag"@example.test`, "legacy@example.test").Scan(&count); err != nil || count != 2 {
				t.Fatalf("callback recipients: count=%d err=%v", count, err)
			}
		})
	}
}

func TestQuotedCallbackLegacyScheduledPayload(t *testing.T) {
	for _, malformed := range []bool{false, true} {
		t.Run(fmt.Sprint(malformed), func(t *testing.T) {
			emailCallbackWorkspace(t)
			due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
			recipient := "legacy@example.test"
			if malformed {
				recipient = "User@tag@example.test"
			}
			capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: legacy@example.test\r\n\r\nBody"), CallbackRecipients: []string{recipient}}
			queueEmailCallbackTestCapture(t, "batch", capture, due)
			var payload string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails`).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			payload = strings.ReplaceAll(payload, `,"CallbackRecipientSelectionKnown":true`, "")
			if _, err := db.Exec(`UPDATE scheduled_emails SET Payload = ?`, payload); err != nil {
				t.Fatal(err)
			}
			err := processScheduledEmails(context.Background(), due)
			if malformed {
				if err == nil {
					t.Fatal("ambiguous legacy value was accepted")
				}
				var queued, captured int
				if err := db.QueryRow(`SELECT COUNT(*) FROM scheduled_emails`).Scan(&queued); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(`SELECT COUNT(*) FROM mailbox`).Scan(&captured); err != nil {
					t.Fatal(err)
				}
				if queued != 1 || captured != 0 {
					t.Fatal("failed legacy release did not preserve queued message")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient = ?`, recipient).Scan(&count); err != nil || count != 1 {
				t.Fatalf("legacy callback lost: %d %v", count, err)
			}
		})
	}
}

func TestQuotedCallbackProvedByStoredMIME(t *testing.T) {
	emailCallbackWorkspace(t)
	body := []byte("From: sender@example.test\r\nTo: \"User@tag\"@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if _, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient = ?`, `"User@tag"@example.test`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("header-proved callback jobs=%d err=%v", count, err)
	}
}
