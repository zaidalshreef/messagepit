package smtpd

import (
	"context"
	"database/sql"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPTrackingHeaders(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name, headers string
		want          *storage.EmailTracking
		unavailable   bool
	}{
		{"absent", "", nil, false},
		{"pass", "X-Mailgun-Track: PASS\r\nX-Mailgun-Track-Clicks: pass\r\n", nil, false},
		{"pass individual settings", "X-Mailgun-Track: yes\r\nX-Mailgun-Track-Opens: pass\r\nX-Mailgun-Track-Clicks: pass\r\n", &storage.EmailTracking{Global: "enabled"}, false},
		{"pass one setting", "X-Mailgun-Track: no\r\nX-Mailgun-Track-Clicks: pass\r\n", &storage.EmailTracking{Global: "disabled", Opens: &no}, false},
		{"overrides", "X-Mailgun-Track: YES\r\nX-Mailgun-Track-Opens: no\r\nX-Mailgun-Track-Clicks: htmlonly\r\n", &storage.EmailTracking{Global: "enabled", Opens: &no, Links: "html-only"}, false},
		{"global-disabled", "X-Mailgun-Track: no\r\n", &storage.EmailTracking{Global: "disabled", Opens: &no, Links: "none"}, false},
		{"individual", "X-Mailgun-Track-Opens: yes\r\n", &storage.EmailTracking{Opens: &yes}, false},
		{"duplicate", "X-Mailgun-Track: yes\r\nx-mailgun-track: no\r\n", nil, true},
		{"empty", "X-Mailgun-Track: \r\n", nil, true},
		{"unknown", "X-Mailgun-Track-Clicks: maybe\r\n", nil, true},
		{"invalid-global-html", "X-Mailgun-Track: htmlonly\r\n", nil, true},
		{"invalid-opens-html", "X-Mailgun-Track-Opens: htmlonly\r\n", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := mail.ReadMessage(strings.NewReader(tc.headers + "\r\nbody"))
			if err != nil {
				t.Fatal(err)
			}
			got, unavailable := mailgun.MIMEHeaderTracking(msg.Header)
			if !reflect.DeepEqual(got, tc.want) || unavailable != tc.unavailable {
				t.Fatalf("got %+v, unavailable %v; want %+v, unavailable %v", got, unavailable, tc.want, tc.unavailable)
			}
		})
	}
}

func TestSMTPTrackingCaptureModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			id, err := fixture.send("X-Mailgun-Track: yes\r\nX-Mailgun-Track-Clicks: htmlonly\r\n")
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			if err != nil || message.Tracking == nil || message.Tracking.Global != "enabled" || message.Tracking.Opens == nil || !*message.Tracking.Opens || message.Tracking.Links != "html-only" || message.TrackingUnavailable {
				t.Fatalf("tracking not captured: %+v, %v", message, err)
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !strings.Contains(string(raw), "X-Mailgun-Track-Clicks: htmlonly") || !strings.Contains(string(raw), "Synthetic body") {
				t.Fatal("original SMTP header or body was not retained")
			}
			passID, err := fixture.send("X-Mailgun-Track: yes\r\nX-Mailgun-Track-Opens: pass\r\nX-Mailgun-Track-Clicks: pass\r\n")
			if err != nil {
				t.Fatal(err)
			}
			passed, err := storage.ReadMessage(passID)
			if err != nil || passed.Tracking == nil || passed.Tracking.Global != "enabled" || passed.Tracking.Opens != nil || passed.Tracking.Links != "" || passed.TrackingUnavailable {
				t.Fatal("explicit Pass settings were inferred or not retained")
			}
			bad, err := fixture.send("X-Mailgun-Track: yes\r\nX-Mailgun-Track: no\r\n")
			if err != nil {
				t.Fatalf("ambiguous headers rejected capture: %v", err)
			}
			message, err = storage.ReadMessage(bad)
			if err != nil || !message.TrackingUnavailable || message.Tracking != nil {
				t.Fatal("ambiguous headers were not reported")
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("tracking capture crossed environments")
			}
		})
	}
}

func TestSMTPTrackingPersonalizedCaptures(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpRecipientVariablesHeader() + "X-Mailgun-Track-Opens: yes\r\n"
	_, err := sendSMTPRecipientVariables(t, fixture, header, []string{"alice@example.test", "badr@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.Tracking == nil || message.Tracking.Opens == nil || message.TrackingUnavailable || !*message.Tracking.Opens {
			t.Fatalf("personalized tracking wrong: %+v %v", message, err)
		}
	}
}

func TestSMTPTrackingSMTPAPIExpansion(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}, "sub": map[string][]string{"-name-": {"Alice", "Badr"}}}) + "X-Mailgun-Track-Opens: no\r\n"
	_, err := sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, header)
	if err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.Tracking == nil || message.Tracking.Opens == nil || message.TrackingUnavailable || *message.Tracking.Opens {
			t.Fatalf("expanded tracking wrong: %+v %v", message, err)
		}
	}
}

func TestSMTPTrackingScheduledRestart(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	due := time.Now().Add(time.Hour).UTC().Format(time.RFC1123Z)
	id, err := fixture.send("X-Mailgun-Deliver-By: " + due + "\r\nX-Mailgun-Track-Opens: invalid\r\n")
	if err != nil {
		t.Fatal(err)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for {
		items := smtpAPIMessages(t, fixture.environment)
		if len(items) == 1 {
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || !message.TrackingUnavailable || message.Tracking != nil {
				t.Fatal("scheduled tracking warning was lost")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled tracking capture was not released")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if other, err := storage.ListScheduledEmails(context.Background(), fixture.other); err != nil || len(other) != 0 {
		t.Fatal("scheduled job crossed environments")
	}
}
