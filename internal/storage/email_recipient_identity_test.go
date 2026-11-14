package storage

import (
	"context"
	"encoding/json"
	"net/mail"
	"reflect"
	"sort"
	"testing"
	"time"
)

func TestMailboxIdentityCallbackRecipients(t *testing.T) {
	values := []string{"User@example.test", "user@example.test", "σ@example.test", "ς@example.test", "User@EXAMPLE.test", "user@EXAMPLE.test"}
	want := []string{"User@example.test", "user@example.test", "σ@example.test", "ς@example.test"}
	for _, explicit := range []bool{false, true} {
		metadata := Metadata{}
		var recipients []string
		if explicit {
			recipients = values
		} else {
			for _, value := range values {
				metadata.Bcc = append(metadata.Bcc, &mail.Address{Address: value})
			}
		}
		got, err := emailCallbackRecipients(metadata, recipients, nil)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("explicit=%t recipients=%q error=%v", explicit, got, err)
		}
	}
	if _, err := emailCallbackRecipients(Metadata{}, []string{"invalid address"}, nil); err == nil {
		t.Fatal("invalid recipient accepted")
	}
}

func TestMailboxIdentityScheduledCallbackRecovery(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: header@example.test\r\nSubject: Synthetic\r\n\r\nBody"), CallbackRecipients: []string{"User@example.test", "user@example.test", "User@EXAMPLE.test"}}
	if _, err := QueueEmailCaptures(ctx, LegacyEnvironmentID, "", []EmailCapture{capture}, nil, due); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_identity_callback BEFORE INSERT ON email_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due); err == nil {
		t.Fatal("callback insertion did not fail")
	}
	if messages, err := ListEnvironmentMessages(LegacyEnvironmentID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatal("failed callback left a partial capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_identity_callback`); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(ctx, due.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT Recipient, Events FROM email_callback_jobs ORDER BY Recipient`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var recipient, encoded string
		if err := rows.Scan(&recipient, &encoded); err != nil {
			t.Fatal(err)
		}
		var events []struct {
			Body json.RawMessage `json:"body"`
		}
		if err := json.Unmarshal([]byte(encoded), &events); err != nil || len(events) != 2 {
			t.Fatal("missing events")
		}
		for _, event := range events {
			var body []map[string]any
			if json.Unmarshal(event.Body, &body) != nil || len(body) != 1 || body[0]["email"] != recipient {
				t.Fatal("wrong callback recipient")
			}
		}
		got = append(got, recipient)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"User@example.test", "user@example.test"}) {
		t.Fatalf("scheduled callback recipients=%q", got)
	}
}
