package twilio

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSimulatedSMSSentTime(t *testing.T) {
	oldDelay := config.TwilioCallbackDelay
	t.Cleanup(func() { config.TwilioCallbackDelay = oldDelay })
	created := time.Date(2026, time.November, 14, 23, 59, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, from, to, service, direction, status, sent string
		delay, age                                       time.Duration
	}{
		{name: "queued", from: "sender", to: "recipient", delay: time.Minute, age: 30 * time.Second, status: "queued"},
		{name: "sent", from: "sender", to: "recipient", delay: time.Minute, age: time.Minute, status: "sent", sent: "Sun, 15 Nov 2026 00:00:00 +0000"},
		{name: "delivered", from: "sender", to: "recipient", delay: time.Minute, age: 3 * time.Minute, status: "delivered", sent: "Sun, 15 Nov 2026 00:00:00 +0000"},
		{name: "undelivered", from: "sender", to: "+15005550011", delay: time.Minute, age: 3 * time.Minute, status: "undelivered", sent: "Sun, 15 Nov 2026 00:00:00 +0000"},
		{name: "failed", from: "sender", to: "+15005550010", delay: time.Minute, age: 3 * time.Minute, status: "failed"},
		{name: "service accepted", to: "recipient", service: "MGsynthetic", delay: time.Minute, age: 30 * time.Second, status: "accepted"},
		{name: "service queued", to: "recipient", service: "MGsynthetic", delay: time.Minute, age: time.Minute, status: "queued"},
		{name: "service sent", to: "recipient", service: "MGsynthetic", delay: time.Minute, age: 2 * time.Minute, status: "sent", sent: "Sun, 15 Nov 2026 00:01:00 +0000"},
		{name: "immediate", from: "sender", to: "recipient", age: time.Second, status: "delivered", sent: "Sat, 14 Nov 2026 23:59:00 +0000"},
		{name: "incoming", to: "recipient", direction: "inbound", age: time.Hour, status: "received"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.TwilioCallbackDelay = tc.delay
			message := storage.SMSMessage{Created: created, From: tc.from, To: tc.to, MessagingServiceSID: tc.service, Direction: tc.direction}
			response := capturedMessageResponse(message, "ACsynthetic", created.Add(tc.age))
			if response.Status != tc.status {
				t.Fatalf("got status %s, want %s", response.Status, tc.status)
			}
			if tc.sent == "" && response.DateSent != nil || tc.sent != "" && (response.DateSent == nil || *response.DateSent != tc.sent) {
				t.Fatalf("unexpected simulated send time for %s: %v", tc.name, response.DateSent)
			}
			encoded, err := json.Marshal(response)
			if err != nil || tc.sent == "" && !strings.Contains(string(encoded), `"date_sent":null`) {
				t.Fatal("response did not include the expected null send time")
			}
		})
	}
}
