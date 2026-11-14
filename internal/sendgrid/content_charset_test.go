package sendgrid

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMailSendTextCharsetPreservesCapturedContent(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			payload := validPayload(t, map[string]any{"content": []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "Café synthetic"}}})
			response := f.request(payload)
			if response.Code != http.StatusAccepted {
				t.Fatalf("valid text request returned %d", response.Code)
			}
			messages := f.messages(t)
			if len(messages) != 1 {
				t.Fatalf("captured %d messages", len(messages))
			}
			message, err := storage.ReadMessage(messages[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(message.Text, "Café synthetic") {
				t.Fatalf("captured text did not preserve the supplied value: %q", message.Text)
			}
		})
	}
}

func TestMailSendTextCharsetsAndPersonalization(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			for _, tc := range []struct {
				name, contentType, value, replacement string
				html                                  bool
			}{
				{"latin", "text/plain; charset=iso-8859-1", "Café -name-", "René", false},
				{"latin multiline", "text/plain; charset=iso-8859-1", strings.Repeat("Café\n", 80) + "-name-", "René", false},
				{"arabic", "text/html; charset=windows-1256", "<p>مرحبا -name-</p>", "بدر", true},
				{"japanese", "text/plain; charset=shift_jis", "日本語 -name-", "東京", false},
				{"ascii", "text/plain; charset=us-ascii", "Hello -name-", "Alice", false},
				{"utf8", "text/plain; charset=utf-8", "مرحبا -name-", "🙂", false},
			} {
				fields := map[string]any{
					"subject": tc.name, "content": []map[string]string{{"type": tc.contentType, "value": tc.value}},
					"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "one@example.test"}, {"email": "two@example.test"}}, "substitutions": map[string]string{"-name-": tc.replacement}},
						{"to": []map[string]string{{"email": "three@example.test"}}, "substitutions": map[string]string{"-name-": "QA"}},
					},
				}
				response := f.request(validPayload(t, fields))
				if response.Code != http.StatusAccepted {
					t.Fatalf("%s returned %d: %s", tc.name, response.Code, response.Body.String())
				}
				found := 0
				for _, summary := range f.messages(t) {
					if summary.Subject != tc.name {
						continue
					}
					found++
					replacement := tc.replacement
					if summary.To[0].Address == "three@example.test" {
						replacement = "QA"
					}
					message, err := storage.ReadMessage(summary.ID)
					if err != nil {
						t.Fatal(err)
					}
					body := message.Text
					if tc.html {
						body = message.HTML
					}
					if want := strings.ReplaceAll(tc.value, "-name-", replacement); !strings.Contains(body, want) {
						t.Fatalf("%s content was not preserved for a recipient", tc.name)
					}
					raw, err := storage.GetMessageRaw(summary.ID)
					if err != nil {
						t.Fatal(err)
					}
					rawMessage, err := mail.ReadMessage(strings.NewReader(string(raw)))
					if err != nil {
						t.Fatal(err)
					}
					_, expectedParams, _ := mime.ParseMediaType(tc.contentType)
					_, actualParams, err := mime.ParseMediaType(rawMessage.Header.Get("Content-Type"))
					if err != nil || !strings.EqualFold(actualParams["charset"], expectedParams["charset"]) {
						t.Fatalf("%s lost its declared charset", tc.name)
					}
					if tc.name == "latin" && summary.To[0].Address == "one@example.test" {
						if rawMessage.Header.Get("Content-Transfer-Encoding") != "base64" {
							t.Fatal("non-UTF-8 text lacked a safe transfer encoding")
						}
						encoded, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, rawMessage.Body))
						if err != nil || string(encoded) != "Caf\xe9 Ren\xe9" {
							t.Fatal("raw MIME did not preserve the declared charset bytes")
						}
					}
				}
				if found != 3 {
					t.Fatalf("%s created %d recipient captures", tc.name, found)
				}
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("charset captures crossed environments")
				}
			}
		})
	}
}

func TestMailSendRejectsUnrepresentableTextBeforeCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized := f
				unauthorized.secret = viewer
				if response := unauthorized.request(validPayload(t, nil)); response.Code != http.StatusUnauthorized {
					t.Fatal("viewer captured a message")
				}
			}
			base := func() map[string]any {
				return map[string]any{
					"content": []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "Hello -name-"}},
					"personalizations": []map[string]any{
						{"to": []map[string]string{{"email": "one@example.test"}}, "substitutions": map[string]string{"-name-": "René"}},
						{"to": []map[string]string{{"email": "two@example.test"}}, "substitutions": map[string]string{"-name-": "🙂"}},
					},
				}
			}
			for _, scheduled := range []bool{false, true} {
				for _, validationOnly := range []bool{false, true} {
					fields := base()
					if scheduled {
						fields["send_at"] = time.Now().Add(time.Hour).Unix()
					}
					if validationOnly {
						fields["mail_settings"] = map[string]any{"sandbox_mode": map[string]any{"enable": true}}
					}
					if response := f.request(validPayload(t, fields)); response.Code != http.StatusBadRequest {
						t.Fatalf("unrepresentable text returned %d", response.Code)
					}
					if len(f.messages(t)) != 0 {
						t.Fatal("later invalid personalization left a capture")
					}
					queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil || len(queued) != 0 {
						t.Fatal("invalid charset left scheduled work")
					}
				}
			}
			for _, charset := range []string{"x-unknown-devlab", "utf-16"} {
				unknown := base()
				unknown["content"] = []map[string]string{{"type": "text/plain; charset=" + charset, "value": "synthetic"}}
				if response := f.request(validPayload(t, unknown)); response.Code != http.StatusBadRequest || len(f.messages(t)) != 0 {
					t.Fatalf("unusable charset %s was silently accepted", charset)
				}
			}
			recipients := make([]map[string]string, 1000)
			for i := range recipients {
				recipients[i] = map[string]string{"email": fmt.Sprintf("recipient-%d@example.test", i)}
			}
			oversized := map[string]any{
				"content":          []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": strings.Repeat("é", 26000)}},
				"personalizations": []map[string]any{{"to": recipients}},
			}
			if response := f.request(validPayload(t, oversized)); response.Code != http.StatusRequestEntityTooLarge || len(f.messages(t)) != 0 {
				t.Fatal("expanded encoded content did not fail before capture")
			}
			valid := base()
			valid["personalizations"].([]map[string]any)[1]["substitutions"] = map[string]string{"-name-": "Alice"}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_charset_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if response := f.request(validPayload(t, valid)); response.Code != http.StatusInternalServerError || len(f.messages(t)) != 0 {
				t.Fatal("charset capture failure did not return an error")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_charset_capture`); err != nil {
				t.Fatal(err)
			}
			valid["send_at"] = time.Now().Add(time.Hour).Unix()
			if response := f.request(validPayload(t, valid)); response.Code != http.StatusAccepted {
				t.Fatalf("valid scheduled retry returned %d", response.Code)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 {
				t.Fatal("valid scheduled retry was not queued")
			}
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), queued[0].ID); err != nil {
				t.Fatal(err)
			}
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(8 * time.Second)
			for len(f.messages(t)) != 2 {
				if time.Now().After(deadline) {
					t.Fatal("valid scheduled retry did not release")
				}
				time.Sleep(50 * time.Millisecond)
			}
			for _, summary := range f.messages(t) {
				message, err := storage.ReadMessage(summary.ID)
				if err != nil || !strings.Contains(message.Text, "Hello ") {
					t.Fatal("scheduled retry lost its text")
				}
				if summary.To[0].Address == "one@example.test" && !strings.Contains(message.Text, "René") {
					t.Fatal("scheduled retry corrupted the charset")
				}
			}
		})
	}
}

func TestMailSendEncodedTextExpansionIsBounded(t *testing.T) {
	msg := &mailSendRequest{
		Content:          []content{{Type: "text/plain; charset=iso-8859-1", Value: strings.Repeat("é", 26000)}},
		Personalizations: []personalization{{To: make([]address, 1000)}},
	}
	prepared := []preparedPersonalization{{content: msg.Content}}
	if err := encodeTextContent(msg, prepared); !errors.Is(err, errExpandedPersonalization) {
		t.Fatalf("expanded encoded content returned %v", err)
	}
}

func TestMailSendCharsetPreservesAMPAlternative(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			parts := []map[string]string{
				{"type": "text/plain; charset=iso-8859-1", "value": "Café"},
				{"type": "text/x-amp-html", "value": "<!doctype html><html amp4email><body>مرحبا</body></html>"},
				{"type": "text/html", "value": "<p>مرحبا</p>"},
			}
			response := f.request(validPayload(t, map[string]any{"content": parts}))
			messages := f.messages(t)
			if response.Code != http.StatusAccepted || len(messages) != 1 {
				t.Fatalf("AMP alternative request returned %d", response.Code)
			}
			raw, err := storage.GetMessageRaw(messages[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			message, err := mail.ReadMessage(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			kind, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
			if err != nil || kind != "multipart/alternative" {
				t.Fatal("content alternatives were not retained")
			}
			reader := multipart.NewReader(message.Body, params["boundary"])
			for i, expected := range []string{"text/plain", "text/x-amp-html", "text/html"} {
				part, err := reader.NextPart()
				if err != nil {
					t.Fatal(err)
				}
				mediaType, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
				if err != nil || mediaType != expected {
					t.Fatalf("alternative %d lost its media type", i)
				}
				var body io.Reader = part
				if part.Header.Get("Content-Transfer-Encoding") == "base64" {
					body = base64.NewDecoder(base64.StdEncoding, part)
				}
				actual, err := io.ReadAll(body)
				want := parts[i]["value"]
				if i == 0 {
					want = "Caf\xe9"
				}
				if err != nil || !strings.Contains(string(actual), want) {
					t.Fatalf("alternative %d lost its content", i)
				}
			}
			if _, err := reader.NextPart(); err != io.EOF {
				t.Fatal("unexpected content alternative")
			}
		})
	}
}
