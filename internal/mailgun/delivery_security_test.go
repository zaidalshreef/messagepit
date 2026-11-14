package mailgun

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestDeliverySecurityHeaderParsing(t *testing.T) {
	for _, tc := range []struct {
		name, headers       string
		require, skip, dkim *bool
		unavailable         bool
	}{
		{"absent", "", nil, nil, nil, false},
		{"supported", "X-Mailgun-Require-TLS: YES\r\nX-Mailgun-Skip-Verification: false\r\nX-Mailgun-Dkim: true\r\n", boolPointer(true), boolPointer(false), boolPointer(true), false},
		{"duplicate", "X-Mailgun-Require-TLS: yes\r\nX-Mailgun-Require-Tls: no\r\n", nil, nil, nil, true},
		{"unsupported", "X-Mailgun-Dkim: pass\r\n", nil, nil, nil, true},
		{"empty", "X-Mailgun-Dkim:\r\n", nil, nil, nil, true},
		{"non-ASCII whitespace", "X-Mailgun-Dkim: \u00a0yes\u00a0\r\n", nil, nil, nil, true},
		{"secondary", "X-Mailgun-Secondary-Dkim: example.test/selector\r\n", nil, nil, nil, true},
		{"secondary public empty", "X-Mailgun-Secondary-Dkim-Public:\r\n", nil, nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message, err := mail.ReadMessage(strings.NewReader(tc.headers + "\r\nBody"))
			if err != nil {
				t.Fatal(err)
			}
			got, unavailable := MIMEHeaderDeliverySecurity(message.Header)
			if unavailable != tc.unavailable {
				t.Fatalf("unexpected unavailable: %v", unavailable)
			}
			if tc.require == nil && tc.skip == nil && tc.dkim == nil {
				if got != nil {
					t.Fatal("absent or ambiguous values were fabricated")
				}
				return
			}
			if got == nil || !equalBool(got.RequireTLS, tc.require) || !equalBool(got.SkipTLSVerification, tc.skip) || !equalBool(got.DKIM, tc.dkim) {
				t.Fatalf("settings mismatch: %+v", got)
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }
func equalBool(a, b *bool) bool    { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func TestDeliverySecurityFormCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"form", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				base := []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
				if format == "mime" {
					base = []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
				}
				request := func(fields []testField, secret string) int {
					if format == "mime" {
						return requestPersonalizedMIME(t, h, fields, h.env, secret).Code
					}
					return h.request(fields, h.env, secret).Code
				}
				options := []testField{textField("o:require-tls", "YES"), textField("o:skip-verification", "no"), textField("o:dkim", "true")}
				if mode == "local" && request(append(append([]testField{}, base...), options...), h.viewer) != http.StatusUnauthorized {
					t.Fatal("viewer captured settings")
				}
				if got := request(append(append([]testField{}, base...), options...), h.writer); got != http.StatusOK {
					t.Fatalf("capture returned %d", got)
				}
				items := batchCaptures(t, h)
				if len(items) != 1 {
					t.Fatal("capture missing")
				}
				message, err := storage.ReadMessage(items[0].ID)
				if err != nil || message.DeliverySecurityUnavailable || message.DeliverySecurity == nil || !equalBool(message.DeliverySecurity.RequireTLS, boolPointer(true)) || !equalBool(message.DeliverySecurity.SkipTLSVerification, boolPointer(false)) || !equalBool(message.DeliverySecurity.DKIM, boolPointer(true)) {
					t.Fatalf("settings missing: %+v %v", message.DeliverySecurity, err)
				}
				if mode != "standalone" {
					other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
					if err != nil || len(other) != 0 {
						t.Fatal("capture crossed environments")
					}
				}
				for _, option := range [][]testField{
					{textField("o:dkim", "maybe")},
					{textField("o:require-tls", "")},
					{textField("o:skip-verification", "yes"), textField("o:skip-verification", "no")},
					{{name: "o:dkim", filename: "synthetic.txt", data: []byte("yes")}},
					{{name: "o:dkim", data: []byte{0xff}}},
					{textField("o:dkim", strings.Repeat("x", maxCustomHeaderBytes+1))},
				} {
					if got := request(append(append([]testField{}, base...), option...), h.writer); got != http.StatusBadRequest {
						t.Fatalf("invalid setting returned %d", got)
					}
				}
				if len(batchCaptures(t, h)) != 1 {
					t.Fatal("invalid settings caused a capture")
				}
				if got := request(base, h.writer); got != http.StatusOK {
					t.Fatalf("retry returned %d", got)
				}
				items = batchCaptures(t, h)
				foundAbsent := false
				for _, item := range items {
					message, err := storage.ReadMessage(item.ID)
					if err != nil {
						t.Fatal(err)
					}
					if message.DeliverySecurity == nil && !message.DeliverySecurityUnavailable {
						foundAbsent = true
					}
				}
				if !foundAbsent {
					t.Fatal("omitted options acquired defaults")
				}
			})
		}
	}
}

func TestMIMEDeliverySecurityPrecedenceAndPersonalization(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Require-TLS: yes\r\nX-Mailgun-Require-TLS: no\r\nX-Mailgun-Dkim: no\r\n\r\nBody"
	base := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}}
	if response := requestPersonalizedMIME(t, h, base, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("ambiguous header returned %d", response.Code)
	}
	messages := batchCaptures(t, h)
	message, err := storage.ReadMessage(messages[0].ID)
	if err != nil || !message.DeliverySecurityUnavailable || message.DeliverySecurity != nil {
		t.Fatal("ambiguous headers not marked unavailable")
	}
	stored, err := storage.GetMessageRaw(messages[0].ID)
	if err != nil || !strings.Contains(string(stored), "X-Mailgun-Require-TLS: yes") {
		t.Fatal("capture did not preserve raw headers")
	}
	if response := requestPersonalizedMIME(t, h, append(base, textField("o:dkim", "yes")), h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("form override returned %d", response.Code)
	}
	for _, item := range batchCaptures(t, h) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !message.DeliverySecurityUnavailable || message.DeliverySecurity != nil {
			t.Fatal("an unrelated form option hid ambiguous TLS headers")
		}
	}
	overridden := append(append([]testField{}, base...), textField("o:require-tls", "no"), textField("o:dkim", "yes"))
	if response := requestPersonalizedMIME(t, h, overridden, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("per-field override returned %d", response.Code)
	}
	found := false
	for _, item := range batchCaptures(t, h) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if security := message.DeliverySecurity; !message.DeliverySecurityUnavailable && security != nil && equalBool(security.DKIM, boolPointer(true)) && equalBool(security.RequireTLS, boolPointer(false)) && security.SkipTLSVerification == nil {
			found = true
		}
	}
	if !found {
		t.Fatal("per-field form value did not override its matching MIME header")
	}
	nonOverlapping := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\nX-Mailgun-Require-TLS: yes\r\nX-Mailgun-Dkim: no\r\n\r\nBody"
	fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(nonOverlapping)}, textField("o:dkim", "yes")}
	if response := requestPersonalizedMIME(t, h, fields, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("non-overlapping options returned %d", response.Code)
	}
	found = false
	for _, item := range batchCaptures(t, h) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if security := message.DeliverySecurity; !message.DeliverySecurityUnavailable && security != nil && equalBool(security.DKIM, boolPointer(true)) && equalBool(security.RequireTLS, boolPointer(true)) {
			found = true
		}
	}
	if !found {
		t.Fatal("non-overlapping header option was lost")
	}
	personalized := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Synthetic\r\nX-Mailgun-Require-TLS: %recipient.flag%\r\n\r\nBody"
	fields = []testField{textField("to", "alice@example.test, bob@example.test"), {name: "message", data: []byte(personalized)}, textField("recipient-variables", `{"alice@example.test":{"flag":"yes"},"bob@example.test":{"flag":"no"}}`)}
	if response := requestPersonalizedMIME(t, h, fields, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("personalized MIME returned %d", response.Code)
	}
	seen := 0
	for _, item := range batchCaptures(t, h) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(message.To) == 1 && (message.To[0].Address == "alice@example.test" || message.To[0].Address == "bob@example.test") {
			seen++
			if message.DeliverySecurityUnavailable || message.DeliverySecurity == nil || !equalBool(message.DeliverySecurity.RequireTLS, boolPointer(message.To[0].Address == "alice@example.test")) {
				t.Fatal("recipient security setting was not personalized")
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d personalized captures", seen)
	}
}

func TestDeliverySecurityScheduledSnapshot(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Scheduled"), textField("text", "Body"), textField("o:require-tls", "yes"), textField("o:deliverytime", time.Now().Add(time.Hour).Format(time.RFC1123Z))}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatalf("scheduled request returned %d", w.Code)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var payload string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE EnvironmentID=?`, h.env).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var queued struct{ Captures []storage.EmailCapture }
	if json.Unmarshal([]byte(payload), &queued) != nil || len(queued.Captures) != 1 || queued.Captures[0].DeliverySecurity == nil || !equalBool(queued.Captures[0].DeliverySecurity.RequireTLS, boolPointer(true)) {
		t.Fatal("scheduled capture lost requested security")
	}
	if len(batchCaptures(t, h)) != 0 {
		t.Fatal("future message was captured immediately")
	}
}

func TestSecondaryDKIMRemainsUnavailableWithFormOverrides(t *testing.T) {
	h := newTemplateHarness(t, "open")
	for _, personalized := range []bool{false, true} {
		to := "recipient@example.test"
		if personalized {
			to = "%recipient%"
		}
		raw := "From: sender@example.test\r\nTo: " + to + "\r\nSubject: Synthetic\r\nX-Mailgun-Secondary-DKIM: example.test/selector\r\n\r\nBody"
		fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}, textField("o:dkim", "yes")}
		if personalized {
			fields[0] = textField("to", "alice@example.test, bob@example.test")
			fields = append(fields, textField("recipient-variables", `{"alice@example.test":{},"bob@example.test":{}}`))
		}
		if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK {
			t.Fatalf("capture returned %d", w.Code)
		}
	}
	messages := batchCaptures(t, h)
	if len(messages) != 3 {
		t.Fatalf("expected three captures, got %d", len(messages))
	}
	for _, item := range messages {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || !message.DeliverySecurityUnavailable || message.DeliverySecurity != nil {
			t.Fatal("secondary signing request was hidden by a form value")
		}
	}
	raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Scheduled\r\nX-Mailgun-Secondary-DKIM-Public:\r\n\r\nBody"
	fields := []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte(raw)}, textField("o:dkim", "no"), textField("o:deliverytime", time.Now().Add(time.Hour).Format(time.RFC1123Z))}
	if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatalf("scheduled request returned %d", w.Code)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var payload string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE EnvironmentID=?`, h.env).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var queued struct{ Captures []storage.EmailCapture }
	if json.Unmarshal([]byte(payload), &queued) != nil || len(queued.Captures) != 1 || !queued.Captures[0].DeliverySecurityUnavailable || queued.Captures[0].DeliverySecurity != nil {
		t.Fatal("scheduled message lost its unavailable state")
	}
}

func TestDeliverySecurityFormPersonalized(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", "alice@example.test, bob@example.test"),
		textField("subject", "Hello %recipient.name%"), textField("text", "Synthetic"),
		textField("recipient-variables", `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`),
		textField("o:require-tls", "yes"), textField("o:skip-verification", "no"),
	}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatalf("personalized form returned %d", w.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatalf("got %d personalized captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.DeliverySecurityUnavailable || message.DeliverySecurity == nil || !equalBool(message.DeliverySecurity.RequireTLS, boolPointer(true)) || !equalBool(message.DeliverySecurity.SkipTLSVerification, boolPointer(false)) || message.DeliverySecurity.DKIM != nil {
			t.Fatal("personalized form lost requested settings")
		}
	}
}
