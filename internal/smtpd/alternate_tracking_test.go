package smtpd

import (
	"context"
	"encoding/base64"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPAlternateTrackingValues(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name, headers string
		want          *storage.EmailTracking
		unavailable   bool
	}{
		{"absent", "", nil, false},
		{"open", "X-PM-TrackOpens: true\r\n", &storage.EmailTracking{Opens: &yes}, false},
		{"false", "X-PM-TrackOpens: FALSE\r\n", &storage.EmailTracking{Opens: &no}, false},
		{"none", "X-PM-TrackLinks: None\r\n", &storage.EmailTracking{Links: "none"}, false},
		{"html and text", "X-PM-TrackLinks: HtmlAndText\r\n", &storage.EmailTracking{Links: "html-and-text"}, false},
		{"html", "X-PM-TrackLinks: HtmlOnly\r\n", &storage.EmailTracking{Links: "html-only"}, false},
		{"text", "X-PM-TrackLinks: TextOnly\r\n", &storage.EmailTracking{Links: "text-only"}, false},
		{"pass other source", "X-Mailgun-Track: pass\r\nX-PM-TrackOpens: true\r\n", &storage.EmailTracking{Opens: &yes}, false},
		{"duplicate", "X-PM-TrackOpens: true\r\nx-pm-trackopens: false\r\n", nil, true},
		{"empty", "X-PM-TrackLinks: \r\n", nil, true},
		{"invalid", "X-PM-TrackOpens: yes\r\n", nil, true},
		{"unknown mode", "X-PM-TrackLinks: htmlonly\r\n", nil, true},
		{"mixed", "X-Mailgun-Track: yes\r\nX-PM-TrackLinks: None\r\n", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message, err := mail.ReadMessage(strings.NewReader(tc.headers + "\r\nbody"))
			if err != nil {
				t.Fatal(err)
			}
			got, unavailable := smtpTracking(message.Header)
			if !reflect.DeepEqual(got, tc.want) || unavailable != tc.unavailable {
				t.Fatalf("got %+v, unavailable %v; want %+v, unavailable %v", got, unavailable, tc.want, tc.unavailable)
			}
		})
	}
}

func TestSMTPAlternateTrackingCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			id, err := fixture.send("X-PM-TrackOpens: true\r\nX-PM-TrackLinks: TextOnly\r\n")
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			if err != nil || message.Tracking == nil || message.Tracking.Opens == nil || !*message.Tracking.Opens || message.Tracking.Links != "text-only" || message.TrackingUnavailable {
				t.Fatalf("requested tracking was not captured: %+v, %v", message, err)
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !strings.Contains(string(raw), "X-PM-TrackLinks: TextOnly") || !strings.Contains(string(raw), "Synthetic body") {
				t.Fatal("original MIME was not retained")
			}
			for _, headers := range []string{
				"X-PM-TrackOpens: true\r\nX-PM-TrackOpens: false\r\n",
				"X-PM-TrackLinks: unknown\r\n",
				"X-PM-TrackOpens: true\r\nX-Mailgun-Track: no\r\n",
			} {
				id, err := fixture.send(headers)
				if err != nil {
					t.Fatal(err)
				}
				invalid, err := storage.ReadMessage(id)
				if err != nil || !invalid.TrackingUnavailable || invalid.Tracking != nil {
					t.Fatalf("ambiguous tracking was not reported: %+v, %v", invalid, err)
				}
			}
			if fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("tracking capture crossed environments")
			}
		})
	}
}

func TestSMTPAlternateTrackingPersonalization(t *testing.T) {
	for _, method := range []string{"recipient-variables", "smtp-api"} {
		t.Run(method, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, "open")
			header := "X-PM-TrackOpens: false\r\nX-PM-TrackLinks: HtmlOnly\r\n"
			var err error
			if method == "recipient-variables" {
				_, err = sendSMTPRecipientVariables(t, fixture, smtpRecipientVariablesHeader()+header, []string{"alice@example.test", "badr@example.test"})
			} else {
				header = smtpAPIHeader(t, map[string]any{"to": []string{"alice@example.test", "badr@example.test"}}) + header
				_, err = sendSMTPAPI(t, fixture, []string{"placeholder@example.test"}, header)
			}
			if err != nil {
				t.Fatal(err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 || len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("personalized captures did not remain in their environment")
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || message.Tracking == nil || message.Tracking.Opens == nil || *message.Tracking.Opens || message.Tracking.Links != "html-only" || message.TrackingUnavailable {
					t.Fatalf("personalized tracking was not captured: %+v, %v", message, err)
				}
			}
		})
	}
}

func TestSMTPAlternateTrackingOverTCP(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			oldEnvironment, oldPolicy := config.OpenCaptureEnvironment, config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() {
				config.OpenCaptureEnvironment, config.ScopedEmailCallbackPolicyFile = oldEnvironment, oldPolicy
			})
			config.ScopedEmailCallbackPolicyFile = ""
			if mode == "open" {
				config.OpenCaptureEnvironment = fixture.environment
			}
			server := &Server{Hostname: "localhost", DisableReverseDNS: true, MsgIDHandler: mailHandler}
			var authentication string
			if mode == "local" {
				token, secret, err := storage.IssueServiceToken(context.Background(), fixture.environment, "SMTP tracking", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				server.AuthHandler, server.AuthIdentity, server.AuthRequired = authHandler, scopedSMTPIdentity, true
				server.AuthMechs = map[string]bool{"PLAIN": true}
				authentication = base64.StdEncoding.EncodeToString([]byte("\x00mpt_" + token.ID + "\x00" + secret))
			}
			client := newSizeSMTPClient(t, server)
			if authentication != "" {
				client.command("AUTH PLAIN "+authentication, 235)
			}
			client.command("MAIL FROM:<sender@example.test>", 250)
			client.command("RCPT TO:<recipient@example.test>", 250)
			sendEnvelopeTestData(t, client, "From: sender@example.test\r\nTo: recipient@example.test\r\nX-PM-TrackOpens: true\r\nX-PM-TrackLinks: HtmlOnly\r\n\r\nSynthetic")
			client.command("QUIT", 221)
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 1 || fixture.other != "" && len(smtpAPIMessages(t, fixture.other)) != 0 {
				t.Fatal("SMTP message was not captured in its environment")
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Tracking == nil || message.Tracking.Opens == nil || !*message.Tracking.Opens || message.Tracking.Links != "html-only" || message.TrackingUnavailable {
				t.Fatalf("SMTP tracking was not captured: %+v, %v", message, err)
			}
		})
	}
}
