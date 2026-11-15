package smtpd

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func sendSMTPAPI(t *testing.T, f smtpScheduleFixture, envelope []string, header string) (string, error) {
	t.Helper()
	body := "From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: SMTP API schedule\r\n" +
		"Message-ID: <smtpapi-scheduled@example.test>\r\nX-PM-Tag: shared-tag\r\n" + header + "\r\nSynthetic body\r\n"
	return saveToDatabase(&net.TCPAddr{}, "sender@example.test", envelope, []byte(body), nil, f.environment, f.token)
}

func smtpAPIMessages(t *testing.T, environment string) []storage.MessageSummary {
	t.Helper()
	var items []storage.MessageSummary
	var err error
	if environment == "" {
		items, err = storage.List(0, 0, 100)
	} else {
		items, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
	}
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func smtpAPIActor(f smtpScheduleFixture) context.Context {
	ctx := context.Background()
	if f.environment == "" {
		return ctx
	}
	if f.token == nil {
		return websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	}
	return websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.token.ID, EnvironmentID: f.environment, Role: access.Developer})
}

func smtpAPIHeader(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return "X-SMTPAPI: " + string(encoded) + "\r\n"
}

func TestSMTPAPIHeaderGlobalSchedule(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMTPScheduleFixture(t, mode)
			due := time.Now().Add(time.Hour).Unix()
			header := smtpAPIHeader(t, map[string]any{"send_at": due, "category": "smtpapi"})
			id, err := sendSMTPAPI(t, f, []string{"recipient@example.test"}, header)
			if err != nil || id == "" {
				t.Fatalf("scheduled SMTP API message failed: %v", err)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || queued[0].ID != id || queued[0].Due.Unix() != due || len(smtpAPIMessages(t, f.environment)) != 0 {
				t.Fatal("SMTP API send_at did not schedule one local capture")
			}
		})
	}
}

func TestSMTPAPIPerRecipientScheduleAndPrivacy(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMTPScheduleFixture(t, mode)
			now := time.Now().Unix()
			header := smtpAPIHeader(t, map[string]any{
				"to":           []string{"alice@example.test", "badr@example.test", "carol@example.test"},
				"send_each_at": []int64{now - 60, now + 4, now + 60},
				"category":     []string{"api-tag"}, "unique_args": map[string]string{"scenario": "synthetic"},
			})
			id, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header)
			if err != nil || id == "" {
				t.Fatalf("mixed SMTP API request failed: %v", err)
			}
			items := smtpAPIMessages(t, f.environment)
			if len(items) != 1 || len(items[0].To) != 1 || items[0].To[0].Address != "alice@example.test" {
				t.Fatal("past recipient was not the only immediate capture")
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || queued[0].ID != id || queued[0].Count != 2 || queued[0].Due.Unix() != now+4 {
				t.Fatal("mixed SMTP API request did not create one pending batch")
			}
			if f.other != "" {
				other, err := storage.ListScheduledEmails(context.Background(), f.other)
				if err != nil || len(other) != 0 {
					t.Fatal("SMTP API pending batch crossed environments")
				}
			}
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(12 * time.Second)
			for {
				queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
				if err != nil {
					t.Fatal(err)
				}
				if len(queued) == 1 && queued[0].Count == 1 && len(smtpAPIMessages(t, f.environment)) == 2 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("first scheduled recipient was not released")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if err := storage.CancelScheduledEmail(smtpAPIActor(f), f.environment, queued[0].ID); err != nil {
				t.Fatal(err)
			}
			items = smtpAPIMessages(t, f.environment)
			for _, item := range items {
				if len(item.To) != 1 || item.To[0].Address == "carol@example.test" {
					t.Fatal("canceled or unexpected recipient was captured")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || strings.Contains(string(raw), "carol@example.test") || strings.Contains(string(raw), "placeholder@example.test") || strings.Contains(string(raw), "send_each_at") {
					t.Fatal("recipient routing data leaked into a raw capture")
				}
				other := "alice@example.test"
				if item.To[0].Address == other {
					other = "badr@example.test"
				}
				if strings.Contains(string(raw), other) || !strings.Contains(string(raw), "Synthetic body") || !strings.Contains(string(raw), `"scenario":"synthetic"`) {
					t.Fatal("recipient isolation or supported event data was lost")
				}
			}
		})
	}
}

func TestSMTPAPIHeaderRejectsInvalidRoutingAndScheduling(t *testing.T) {
	f := newSMTPScheduleFixture(t, "open")
	now := time.Now().Unix()
	for name, header := range map[string]string{
		"malformed":                  `X-SMTPAPI: {"send_at":` + "\r\n",
		"repeated":                   "X-SMTPAPI: {}\r\nX-SMTPAPI: {}\r\n",
		"duplicate field":            fmt.Sprintf("X-SMTPAPI: {\"send_at\":%d,\"SEND_AT\":%d}\r\n", now+10, now+20),
		"null":                       smtpAPIHeader(t, map[string]any{"send_at": nil}),
		"fraction":                   "X-SMTPAPI: {\"send_at\":1.5}\r\n",
		"too late":                   smtpAPIHeader(t, map[string]any{"send_at": now + 73*3600}),
		"both scheduling fields":     smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test"}, "send_at": now + 10, "send_each_at": []int64{now + 10}}),
		"wrong recipient count":      smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "two@example.test"}, "send_each_at": []int64{now + 10}}),
		"invalid recipient":          smtpAPIHeader(t, map[string]any{"to": []string{"not an address"}}),
		"duplicate recipient":        smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "one@EXAMPLE.test"}}),
		"unsupported filters":        smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test"}, "filters": map[string]any{"footer": "unsupported"}}),
		"provider batch ID":          smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test"}, "batch_id": "synthetic"}),
		"conflicting provider dates": smtpAPIHeader(t, map[string]any{"send_at": now + 10}) + "X-Mailgun-Deliver-By: " + time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z) + "\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header)
			if err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("invalid SMTP API request returned %v", err)
			}
		})
	}
	if len(smtpAPIMessages(t, f.environment)) != 0 {
		t.Fatal("invalid SMTP API request captured a message")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
		t.Fatal("invalid SMTP API request queued work")
	}
}

func TestSMTPAPIEnvelopeRecipientsAndPolicies(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMTPScheduleFixture(t, mode)
			oldMax, oldAllowed := config.SMTPMaxRecipients, config.SMTPAllowedRecipientsRegexp
			defer func() { config.SMTPMaxRecipients, config.SMTPAllowedRecipientsRegexp = oldMax, oldAllowed }()
			config.SMTPMaxRecipients = 2
			config.SMTPAllowedRecipientsRegexp = regexp.MustCompile(`@example\.test$`)
			now := time.Now().Unix()
			header := smtpAPIHeader(t, map[string]any{"send_each_at": []int64{0, now + 3600}})
			id, err := sendSMTPAPI(t, f, []string{"first@example.test", "second@example.test"}, header)
			if err != nil || id == "" {
				t.Fatalf("envelope scheduling failed: %v", err)
			}
			items := smtpAPIMessages(t, f.environment)
			if len(items) != 1 || len(items[0].To) != 1 || items[0].To[0].Address != "first@example.test" {
				t.Fatal("per-recipient times did not follow envelope order")
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || queued[0].Count != 1 || queued[0].Due.Unix() != now+3600 {
				t.Fatal("second envelope recipient was not scheduled")
			}
			for name, recipients := range map[string][]string{
				"disallowed": {"valid@example.test", "blocked@elsewhere.test"},
				"too many":   {"one@example.test", "two@example.test", "three@example.test"},
			} {
				t.Run(name, func(t *testing.T) {
					_, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, smtpAPIHeader(t, map[string]any{"to": recipients}))
					if err == nil || !strings.HasPrefix(err.Error(), "550 ") {
						t.Fatalf("recipient policy returned %v", err)
					}
				})
			}
			if len(smtpAPIMessages(t, f.environment)) != 1 {
				t.Fatal("rejected recipients created a capture")
			}
		})
	}
}

func TestSMTPAPIExpandedHeadersRejectPrivateCopies(t *testing.T) {
	f := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test", "two@example.test"}})
	for name, extra := range map[string]string{
		"private cc": "Cc: two@example.test\r\n",
		"resent":     "Resent-To: somebody@example.test\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, extra+header); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
				t.Fatalf("unsafe routing header returned %v", err)
			}
		})
	}
	if _, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, "Bcc: audit@example.test, two@example.test\r\n"+header); err != nil {
		t.Fatalf("safe blind-copy metadata failed: %v", err)
	}
	items := smtpAPIMessages(t, f.environment)
	if len(items) != 2 {
		t.Fatalf("expanded send captured %d messages", len(items))
	}
	for _, item := range items {
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || strings.Contains(strings.ToLower(string(raw)), "bcc:") || strings.Contains(string(raw), "audit@example.test") {
			t.Fatal("raw capture exposed a blind-copy header")
		}
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.Bcc) != 1 || message.Bcc[0].Address != "audit@example.test" {
			t.Fatal("non-target blind-copy metadata was not retained")
		}
	}
}

func TestSMTPAPIExpansionWithStandaloneRelayIsRejected(t *testing.T) {
	f := newSMTPScheduleFixture(t, "standalone")
	config.SMTPRelayAll = true
	header := smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test"}})
	if _, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
		t.Fatalf("expansion with automatic relay returned %v", err)
	}
	if len(smtpAPIMessages(t, "")) != 0 {
		t.Fatal("relay conflict captured a message")
	}
}

func TestSMTPAPIExpandedAllowsEmptyAddressHeaders(t *testing.T) {
	for _, name := range []string{"Bcc", "Cc"} {
		t.Run(name, func(t *testing.T) {
			f := newSMTPScheduleFixture(t, "open")
			header := name + ": \r\n" + smtpAPIHeader(t, map[string]any{"to": []string{"one@example.test"}})
			if id, err := sendSMTPAPI(t, f, []string{"placeholder@example.test"}, header); err != nil || id == "" {
				t.Fatalf("empty %s header was rejected: %v", name, err)
			}
		})
	}
}
