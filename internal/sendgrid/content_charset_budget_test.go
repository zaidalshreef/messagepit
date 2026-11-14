package sendgrid

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func charsetWorkFixture(personalizations, partsPerMessage int) (*mailSendRequest, []preparedPersonalization) {
	msg := &mailSendRequest{Content: make([]content, partsPerMessage), Personalizations: make([]personalization, personalizations)}
	for i := range msg.Content {
		msg.Content[i] = content{Type: "text/plain; charset=iso-8859-1", Value: "é"}
	}
	prepared := make([]preparedPersonalization, personalizations)
	for i := range prepared {
		msg.Personalizations[i].To = []address{{Email: "recipient@example.test"}}
		prepared[i].content = msg.Content
	}
	return msg, prepared
}

func TestMailSendCharsetEncodingWorkIsBounded(t *testing.T) {
	const personalizations, partsPerMessage = 100, 100
	msg, prepared := charsetWorkFixture(personalizations, partsPerMessage)
	started := time.Now()
	err := encodeTextContent(msg, prepared)
	t.Logf("%d personalizations x %d non-UTF-8 parts, encoded data below 32 MiB: %v", personalizations, partsPerMessage, time.Since(started))
	if !errors.Is(err, errTextCharsetWorkLimit) {
		t.Fatalf("excess charset work returned %v, want bounded rejection", err)
	}
}

func TestMailSendCharsetWorkLimitBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		personalizations, parts int
		reject                  bool
	}{
		{"thousand one-part personalizations", 1000, 1, false},
		{"exact limit", 512, 8, false},
		{"one over limit", 241, 17, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg, prepared := charsetWorkFixture(tc.personalizations, tc.parts)
			err := encodeTextContent(msg, prepared)
			if tc.reject {
				if !errors.Is(err, errTextCharsetWorkLimit) || prepared[0].content[0].transferBase64 {
					t.Fatal("over-limit work was not rejected before encoding")
				}
			} else if err != nil || !prepared[len(prepared)-1].content[tc.parts-1].transferBase64 {
				t.Fatalf("within-limit work failed: %v", err)
			}
		})
	}
}

func TestMailSendCharsetWorkLimitCountsOnlyNonUTFParts(t *testing.T) {
	msg, prepared := charsetWorkFixture(1000, 10)
	for i := 1; i < len(msg.Content); i++ {
		msg.Content[i].Type = "text/plain; charset=utf-8"
	}
	if err := encodeTextContent(msg, prepared); err != nil {
		t.Fatalf("one thousand non-UTF-8 parts were rejected: %v", err)
	}
	if !prepared[999].content[0].transferBase64 || prepared[999].content[1].transferBase64 {
		t.Fatal("mixed charset parts were not preserved")
	}
}

func TestMailSendCharsetWorkLimitUsesPreparedParts(t *testing.T) {
	msg, prepared := charsetWorkFixture(241, 17)
	for i := range prepared {
		prepared[i].content = []content{{Type: "text/plain; charset=utf-8", Value: "Template text"}}
	}
	if err := encodeTextContent(msg, prepared); err != nil {
		t.Fatalf("UTF-8 prepared content was rejected: %v", err)
	}
	for i := range msg.Content {
		msg.Content[i].Type = "text/plain; charset=utf-8"
	}
	for i := range prepared {
		prepared[i].content = make([]content, 17)
		for j := range prepared[i].content {
			prepared[i].content[j] = content{Type: "text/plain; charset=iso-8859-1", Value: "é"}
		}
	}
	if err := encodeTextContent(msg, prepared); !errors.Is(err, errTextCharsetWorkLimit) {
		t.Fatalf("non-UTF-8 prepared content returned %v", err)
	}
}

func TestMailSendCharsetWorkLimitBeforeCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-work-key"
				f.secret = config.SendGridAPIKey
			}
			if mode != "open" {
				unauthorized := f
				unauthorized.secret = "synthetic-invalid-key"
				if response := unauthorized.request(validPayload(t, nil)); response.Code != http.StatusUnauthorized {
					t.Fatal("invalid credential was accepted")
				}
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized := f
				unauthorized.secret = viewer
				if response := unauthorized.request(validPayload(t, nil)); response.Code != http.StatusUnauthorized {
					t.Fatal("viewer credential was accepted")
				}
			}
			parts := make([]map[string]string, 17)
			for i := range parts {
				parts[i] = map[string]string{"type": "text/plain; charset=iso-8859-1", "value": "Hello -name-"}
			}
			personalizations := make([]map[string]any, 241)
			for i := range personalizations {
				personalizations[i] = map[string]any{"to": []map[string]string{{"email": fmt.Sprintf("recipient-%d@example.test", i)}}, "substitutions": map[string]string{"-name-": "René"}}
			}
			fields := map[string]any{"content": parts, "personalizations": personalizations}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_charset_work BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			for _, variant := range []string{"immediate", "scheduled", "validation"} {
				delete(fields, "send_at")
				delete(fields, "mail_settings")
				switch variant {
				case "scheduled":
					fields["send_at"] = time.Now().Add(time.Hour).Unix()
				case "validation":
					fields["mail_settings"] = map[string]any{"sandbox_mode": map[string]any{"enable": true}}
				}
				response := f.request(validPayload(t, fields))
				if response.Code != http.StatusRequestEntityTooLarge || !strings.Contains(response.Body.String(), "too many non-UTF-8 text parts") {
					t.Fatalf("%s over-limit request returned %d", variant, response.Code)
				}
				if len(f.messages(t)) != 0 {
					t.Fatal("over-limit request left captures")
				}
				queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
				if err != nil || len(queued) != 0 {
					t.Fatal("over-limit request left scheduled work")
				}
			}
			valid := validPayload(t, map[string]any{
				"content":          []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "Hello -name-"}},
				"personalizations": []map[string]any{{"to": []map[string]string{{"email": "one@example.test"}}, "substitutions": map[string]string{"-name-": "René"}}},
			})
			if response := f.request(valid); response.Code != http.StatusInternalServerError || len(f.messages(t)) != 0 {
				t.Fatal("synthetic storage failure did not roll back")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_charset_work`); err != nil {
				t.Fatal(err)
			}
			if response := f.request(valid); response.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
				t.Fatal("valid personalized request did not recover")
			}
			message, err := storage.ReadMessage(f.messages(t)[0].ID)
			if err != nil || !strings.Contains(message.Text, "Hello René") {
				t.Fatal("valid personalized content changed")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("charset work crossed environments")
				}
			}
		})
	}
}

func TestMailSendCharsetThousandPersonalizations(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	personalizations := make([]map[string]any, 1000)
	for i := range personalizations {
		personalizations[i] = map[string]any{"to": []map[string]string{{"email": fmt.Sprintf("recipient-%d@example.test", i)}}}
	}
	fields := map[string]any{
		"content":          []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "Café"}},
		"personalizations": personalizations,
	}
	if response := f.request(validPayload(t, fields)); response.Code != http.StatusAccepted || storage.CountTotal() != 1000 {
		t.Fatalf("one thousand one-part personalizations returned %d", response.Code)
	}
	messages := f.messages(t)
	if len(messages) == 0 {
		t.Fatal("expected a charset capture")
	}
	message, err := storage.ReadMessage(messages[0].ID)
	if err != nil || !strings.Contains(message.Text, "Café") {
		t.Fatal("large valid batch lost its text")
	}
}

func TestMailSendCharsetWorkLimitDoesNotCountOverriddenTemplateInput(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	template, err := storage.CreateEmailTemplate(ctx, f.environment, storage.EmailTemplate{Name: "Synthetic", Subject: "Template subject", Text: "Template text"})
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]map[string]string, 17)
	for i := range parts {
		parts[i] = map[string]string{"type": "text/plain; charset=iso-8859-1", "value": "Unused"}
	}
	parts[0]["type"] = "text/plain; charset=x-unknown-devlab"
	personalizations := make([]map[string]any, 241)
	for i := range personalizations {
		personalizations[i] = map[string]any{"to": []map[string]string{{"email": fmt.Sprintf("recipient-%d@example.test", i)}}}
	}
	fields := map[string]any{"template_id": template.ID, "content": parts, "personalizations": personalizations}
	if response := f.request(validPayload(t, fields)); response.Code != http.StatusAccepted || storage.CountTotal() != 241 {
		t.Fatalf("template override returned %d", response.Code)
	}
}
