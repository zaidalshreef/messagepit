package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailCaptureSourceValidation(t *testing.T) {
	for _, domain := range []string{"localhost", "example.test", "a-b.example", strings.Repeat("a", 63) + ".test"} {
		if !ValidEmailSourceDomain(domain) {
			t.Fatalf("valid domain rejected: %q", domain)
		}
	}
	for _, domain := range []string{"", "Example.test", "a..test", ".test", "test.", "-a.test", "a-.test", "a_b.test", "a/test", "a test", "é.test", strings.Repeat("a", 64)} {
		if ValidEmailSourceDomain(domain) {
			t.Fatalf("invalid domain accepted: %q", domain)
		}
	}
	if !ValidEmailCaptureSource(nil) {
		t.Fatal("nil source rejected")
	}
	for _, source := range []*EmailCaptureSource{
		{Domain: "example.test"},
		{Domain: "Example.test", Recipients: []string{"person@example.test"}},
		{Domain: "example.test", Recipients: []string{"Not an address"}},
		{Domain: "example.test", Recipients: []string{"Person <person@example.test>"}},
		{Domain: "example.test", Recipients: []string{"person@example.test", "person@EXAMPLE.TEST"}},
		{Domain: "example.test", Recipients: []string{strings.Repeat("a", 2049) + "@example.test"}},
	} {
		if ValidEmailCaptureSource(source) {
			t.Fatalf("invalid source accepted: %#v", source)
		}
	}
	if !ValidEmailCaptureSource(&EmailCaptureSource{Domain: "example.test", Recipients: []string{"person@example.test", `"quoted local"@example.test`}}) {
		t.Fatal("valid canonical recipients rejected")
	}
	body := []byte("From: sender@example.test\r\nTo: visible@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	if EmailCaptureWeight(EmailCapture{Body: body, Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"one@example.test"}}}) <= len(body) {
		t.Fatal("source was omitted from capture weight")
	}
}

func TestEmailCaptureSourcePersistenceAndEvents(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			username := "mailgun"
			body := []byte("From: sender@example.test\r\nTo: visible@example.test\r\nMessage-ID: <shared@example.test>\r\nSubject: Synthetic\r\n\r\nBody")
			original := &EmailCaptureSource{Domain: "example.test", Recipients: []string{"one@example.test", "two@example.test"}}
			bad := EmailCapture{Body: body, Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"invalid"}}}
			if _, err := StoreEmailCapturesInEnvironment(f.ctx, f.env, []EmailCapture{{Body: body, Source: original}, bad}, &username); err == nil {
				t.Fatal("invalid source batch was accepted")
			}
			if existing, err := ListEnvironmentMessages(f.env, 0, 0, 10); err != nil || len(existing) != 0 {
				t.Fatal("invalid source batch left a partial capture")
			}
			captures := []EmailCapture{{Body: body, Source: original}, {Body: body, Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"three@example.test"}}}, {Body: body}}
			ids, err := StoreEmailCapturesInEnvironment(f.ctx, f.env, captures, &username)
			if err != nil || len(ids) != 3 || ids[0] == ids[1] {
				t.Fatalf("capture: ids=%d error=%v", len(ids), err)
			}
			original.Recipients[0] = "mutated@example.test"
			source, err := ReadEmailCaptureSource(f.ctx, f.env, username, "example.test", ids[0])
			if err != nil || source.Recipients[0] != "one@example.test" {
				t.Fatalf("persisted source changed: %v", err)
			}
			source.Recipients[0] = "mutated-again@example.test"
			source, err = ReadEmailCaptureSource(f.ctx, f.env, username, "example.test", ids[0])
			if err != nil || source.Recipients[0] != "one@example.test" {
				t.Fatal("caller changed stored source")
			}
			message, err := ReadMessageContext(f.ctx, ids[0])
			if err != nil || message.SourceDomain != "example.test" {
				t.Fatalf("detail source domain: %v", err)
			}
			encoded, err := json.Marshal(message)
			if err != nil || strings.Contains(string(encoded), "one@example.test") || strings.Contains(string(encoded), "two@example.test") {
				t.Fatal("detail exposed private envelope")
			}
			if _, err := ReadEmailCaptureSource(f.ctx, f.env, username, "example.test", ids[2]); !errors.Is(err, ErrRecordNotFound) {
				t.Fatal("legacy source was inferred")
			}
			if _, err := ReadEmailCaptureSource(f.ctx, f.other, username, "example.test", ids[0]); !errors.Is(err, ErrRecordNotFound) {
				t.Fatal("source crossed environments")
			}
			if ok, err := EmailSourceMatches(f.ctx, f.env, username, "other.test", ids[0]); err != nil || ok {
				t.Fatal("source crossed domains")
			}
			if ok, err := EmailSourceMatches(f.ctx, f.env, "other", "example.test", ids[0]); err != nil || ok {
				t.Fatal("source crossed adapters")
			}
			var all []EmailSourceEvent
			after, index := "", -1
			for page := 0; page < 5; page++ {
				items, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "shared@example.test", after, index, 1)
				if err != nil {
					t.Fatal(err)
				}
				if len(items) == 0 {
					break
				}
				all = append(all, items[0])
				after, index = items[0].RecordID, items[0].RecipientIndex
			}
			if len(all) != 3 || all[0].RecordID == all[2].RecordID || all[0].CapturedAt <= 0 {
				t.Fatalf("incorrect pagination: %#v", all)
			}
			for i := 1; i < len(all); i++ {
				if all[i].RecordID < all[i-1].RecordID || all[i].RecordID == all[i-1].RecordID && all[i].RecipientIndex <= all[i-1].RecipientIndex {
					t.Fatal("unstable ordering")
				}
			}
			if events, err := ListEmailSourceEvents(f.ctx, f.other, username, "example.test", "", "", -1, 301); err != nil || len(events) != 0 {
				t.Fatal("events crossed environments")
			}
			if _, err := ListEmailSourceEvents(f.ctx, "", username, "example.test", "", "", -1, 10); !errors.Is(err, ErrEnvironmentNotFound) {
				t.Fatal("workspace allowed missing environment")
			}
			if _, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", "latest", 0, 10); !errors.Is(err, ErrInvalidCapturePage) {
				t.Fatal("latest cursor was accepted")
			}
			canceled, cancel := context.WithCancel(f.ctx)
			cancel()
			if _, err := ListEmailSourceEvents(canceled, f.env, username, "example.test", "", "", -1, 10); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}
			if _, err := db.Exec(`DELETE FROM mailbox_data WHERE ID=?`, ids[0]); err != nil {
				t.Fatal(err)
			}
			if ok, err := EmailSourceMatches(f.ctx, f.env, username, "example.test", ids[0]); err != nil || ok {
				t.Fatal("source matched missing body")
			}
			if events, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", "", -1, 301); err != nil || len(events) != 1 || events[0].RecordID != ids[1] {
				t.Fatalf("missing body appeared in events: %v", err)
			}
			remaining, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", ids[0], 1, 10)
			if err != nil || (ids[1] > ids[0] && (len(remaining) != 1 || remaining[0].RecordID != ids[1])) || (ids[1] < ids[0] && len(remaining) != 0) {
				t.Fatalf("deleted cursor did not remain usable: %v", err)
			}
		})
	}
}

func TestEmailCaptureSourceLargeRecipientPagination(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	username := "mailgun"
	recipients := make([]string, MaxEmailBatchMessages)
	for i := range recipients {
		recipients[i] = fmt.Sprintf("recipient-%04d@example.test", i)
	}
	source := &EmailCaptureSource{Domain: "example.test", Recipients: recipients}
	if !ValidEmailCaptureSource(source) {
		t.Fatal("maximum recipient set rejected")
	}
	tooMany := &EmailCaptureSource{Domain: source.Domain, Recipients: append(append([]string(nil), recipients...), "extra@example.test")}
	if ValidEmailCaptureSource(tooMany) {
		t.Fatal("too many recipients accepted")
	}
	ids, err := StoreEmailCapturesInEnvironment(f.ctx, f.env, []EmailCapture{{Body: []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody"), Source: source}}, &username)
	if err != nil {
		t.Fatal(err)
	}
	count, after, index := 0, "", -1
	for {
		items, err := ListEmailSourceEvents(f.ctx, f.env, username, source.Domain, "", after, index, 301)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 0 {
			break
		}
		for _, event := range items {
			if count >= len(recipients) || event.RecordID != ids[0] || event.RecipientIndex != count || event.Recipient != recipients[count] {
				t.Fatal("recipient cursor skipped, repeated or reordered an event")
			}
			count++
		}
		after, index = items[len(items)-1].RecordID, items[len(items)-1].RecipientIndex
	}
	if count != len(recipients) {
		t.Fatalf("got %d recipient events, want %d", count, len(recipients))
	}
}

func TestEmailCaptureSourceScheduledRoundTrip(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	username := "mailgun"
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: one@example.test\r\nMessage-ID: <schedule@example.test>\r\nSubject: Scheduled\r\n\r\nBody"), Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"one@example.test"}}}
	due := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	if _, err := QueueEmailCaptures(f.ctx, f.env, "", []EmailCapture{capture}, &username, due); err != nil {
		t.Fatal(err)
	}
	if events, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", "", -1, 10); err != nil || len(events) != 0 {
		t.Fatal("queued message was exposed before release")
	}
	capture.Source.Recipients[0] = "mutated@example.test"
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if err := processScheduledEmails(f.ctx, due.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	events, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", "", -1, 10)
	if err != nil || len(events) != 1 || events[0].Recipient != "one@example.test" {
		t.Fatalf("released source lost: %v", err)
	}
}

func TestEmailCaptureSourceCorrupt(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	username := "mailgun"
	body := []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	ids, err := StoreEmailCapturesInEnvironment(f.ctx, f.env, []EmailCapture{{Body: body, Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"one@example.test"}}}}, &username)
	if err != nil {
		t.Fatal(err)
	}
	var original string
	if err := db.QueryRow(`SELECT Metadata FROM mailbox WHERE ID=?`, ids[0]).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"Username":"mailgun","Source":{"Domain":"example.test","Recipients":["bad"]},"CapturedAt":1}`,
		`{"Username":"mailgun","Source":{"Domain":"example.test","Domain":"other.test","Recipients":["one@example.test"]},"CapturedAt":1}`,
		`{"Username":"mailgun","Source":{"Domain":"example.test","Recipients":["one@example.test"]},"Source":{"Domain":"other.test","Recipients":["one@example.test"]},"CapturedAt":1}`,
		`{"Username":"mailgun","Source":{"Domain":"example.test","Recipients":["one@example.test"]}}`,
		`{"Username":"mailgun","Source":{"Domain":"example.test","Recipients":["one@example.test"]},"CapturedAt":1,"capturedat":2}`,
		`{"Username":"mailgun","Source":{"Domain":"example.test","Recipients":["one@example.test"],"extra":true},"CapturedAt":1}`,
	} {
		if _, err := db.Exec(`UPDATE mailbox SET Metadata=? WHERE ID=?`, bad, ids[0]); err != nil {
			t.Fatal(err)
		}
		if _, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", "", -1, 10); !errors.Is(err, ErrUnreadableCapture) {
			t.Fatalf("corrupt source accepted: %v", err)
		}
		if _, err := ReadEmailCaptureSource(f.ctx, f.env, username, "example.test", ids[0]); !errors.Is(err, ErrUnreadableCapture) {
			t.Fatalf("corrupt source read: %v", err)
		}
		if _, err := ReadMessageContext(f.ctx, ids[0]); !errors.Is(err, ErrUnreadableCapture) {
			t.Fatalf("corrupt source in shared detail: %v", err)
		}
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata='invalid json' WHERE ID=?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	if events, err := ListEmailSourceEvents(f.ctx, f.env, username, "example.test", "", "", -1, 10); err != nil || len(events) != 0 {
		t.Fatalf("malformed legacy JSON broke discovery: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata=? WHERE ID=?`, original, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEnvironmentRecord(f.ctx, "email", ids[0], f.env); err != nil {
		t.Fatal(err)
	}
	if ok, err := EmailSourceMatches(f.ctx, f.env, username, "example.test", ids[0]); err != nil || ok {
		t.Fatal("deleted source remained")
	}
}

func TestEmailCaptureSourceStandaloneAndCompressionFlag(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	config.OpenWorkspace, config.LocalAuth = false, false
	username := "mailgun"
	capture := EmailCapture{Body: []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n\r\nBody"), Source: &EmailCaptureSource{Domain: "example.test", Recipients: []string{"one@example.test"}}}
	id, err := StoreStandaloneEmailCapture(capture, &username)
	if err != nil {
		t.Fatal(err)
	}
	events, err := ListEmailSourceEvents(f.ctx, "", username, "example.test", "", "", -1, 10)
	if err != nil || len(events) != 1 || events[0].RecordID != id {
		t.Fatalf("standalone discovery: %v", err)
	}
	if _, err := db.Exec(`UPDATE mailbox_data SET Compressed=2 WHERE ID=?`, id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenStandaloneEmailReader(f.ctx, id); err == nil {
		t.Fatal("invalid compression flag accepted")
	}
	if matches, err := EmailSourceMatches(f.ctx, "", username, "example.test", id); err != nil || matches {
		t.Fatal("invalid compression advertised as retained")
	}
	if _, err := db.Exec(`UPDATE mailbox_data SET Compressed=0, Email='damaged' WHERE ID=?`, id); err != nil {
		t.Fatal(err)
	}
	if matches, err := EmailSourceMatches(f.ctx, "", username, "example.test", id); err != nil || matches {
		t.Fatal("truncated uncompressed body advertised as retained")
	}
	if _, err := db.Exec(`UPDATE mailbox_data SET Compressed=0, Email=? WHERE ID=?`, string(capture.Body), id); err != nil {
		t.Fatal(err)
	}
	reader, _, err := OpenStandaloneEmailReader(f.ctx, id)
	if err != nil {
		t.Fatalf("reader did not recover: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
}
