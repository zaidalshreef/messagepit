package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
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

func footerFields() map[string]any {
	return map[string]any{
		"subject": "Synthetic footer",
		"content": []map[string]string{
			{"type": "text/plain", "value": "Hello -name-"},
			{"type": "text/html", "value": `<html><body><p>Hello -name-</p></body></html>`},
		},
		"personalizations": []map[string]any{
			{"to": []map[string]string{{"email": "one@example.test"}}, "substitutions": map[string]string{"-name-": "Alice"}},
			{"to": []map[string]string{{"email": "two@example.test"}}, "substitutions": map[string]string{"-name-": "بدر"}},
		},
		"mail_settings": map[string]any{"footer": map[string]any{
			"enable": true, "text": "Footer -name-", "html": "<p>تذييل -name-</p>",
		}},
	}
}

func TestCapturedMailFooter(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			if w := f.request(validPayload(t, footerFields())); w.Code != http.StatusAccepted {
				t.Fatalf("capture returned %d: %s", w.Code, w.Body.String())
			}
			messages := f.messages(t)
			if len(messages) != 2 {
				t.Fatalf("got %d captures", len(messages))
			}
			for _, item := range messages {
				message, err := storage.GetMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				name := "Alice"
				if item.To[0].Address == "two@example.test" {
					name = "بدر"
				}
				if !strings.Contains(message.Text, "Hello "+name+"\nFooter -name-") || !strings.Contains(message.HTML, "<p>Hello "+name+"</p><p>تذييل -name-</p></body>") {
					t.Fatal("capture did not retain its personalized body and literal footer")
				}
			}
			if f.other != "" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("footer capture crossed environments")
				}
			}
			fields := footerFields()
			fields["personalizations"] = []map[string]any{
				{"to": []map[string]string{{"email": "three@example.test"}}},
				{"to": []map[string]string{{"email": "four@example.test"}}},
			}
			fields["mail_settings"].(map[string]any)["sandbox_mode"] = map[string]any{"enable": false}
			if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
				t.Fatalf("footer with shared content returned %d", w.Code)
			}
			for _, item := range f.messages(t) {
				message, err := storage.GetMessage(item.ID)
				if err != nil || strings.Count(message.Text, "Footer -name-") != 1 {
					t.Fatal("shared content received a missing or duplicate footer")
				}
			}
			fields = footerFields()
			fields["mail_settings"] = map[string]any{"footer": map[string]any{"enable": false, "text": "should-not-appear"}}
			if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
				t.Fatalf("disabled footer returned %d", w.Code)
			}
			for _, item := range f.messages(t) {
				message, err := storage.GetMessage(item.ID)
				if err != nil || strings.Contains(message.Text, "should-not-appear") {
					t.Fatal("disabled footer modified a capture")
				}
			}
		})
	}
}

func TestTemplateMailFooter(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{
		ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer,
	})
	template, err := storage.CreateEmailTemplate(actor, f.environment, storage.EmailTemplate{
		Name: "Synthetic footer template", Subject: "Hello {{name}}", Text: "Text {{name}}", HTML: "<p>HTML {{name}}</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	fields := footerFields()
	fields["template_id"] = template.ID
	fields["personalizations"] = []map[string]any{{"to": []map[string]string{{"email": "one@example.test"}}, "dynamic_template_data": map[string]any{"name": "بدر"}}}
	if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
		t.Fatalf("template with footer returned %d: %s", w.Code, w.Body.String())
	}
	messages := f.messages(t)
	if len(messages) != 1 {
		t.Fatalf("template produced %d captures", len(messages))
	}
	message, err := storage.GetMessage(messages[0].ID)
	if err != nil || !strings.Contains(message.Text, "Text بدر\nFooter -name-") || !strings.Contains(message.HTML, "<p>HTML بدر</p><p>تذييل -name-</p>") {
		t.Fatal("template capture did not retain rendered content and footer")
	}
}

func TestMailFooterValidationAndRecovery(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	for name, raw := range map[string]string{
		"null": `null`, "array": `[]`, "null enable": `{"enable":null}`,
		"spaced null enable": `{"enable": null }`, "string enable": `{"enable":"true"}`,
		"null text": `{"enable":true,"text":null}`, "unknown": `{"enable":true,"text":"x","extra":1}`,
		"duplicate":         `{"enable":true,"text":"x","Text":"y"}`,
		"invalid surrogate": `{"enable":true,"text":"\ud800"}`,
		"oversized":         `{"enable":true,"text":"` + strings.Repeat("x", (64<<10)+1) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			fields := footerFields()
			fields["mail_settings"] = json.RawMessage(`{"footer":` + raw + `}`)
			if w := f.request(validPayload(t, fields)); w.Code != http.StatusBadRequest {
				t.Fatalf("invalid footer returned %d", w.Code)
			}
		})
	}
	if storage.CountTotal() != 0 {
		t.Fatal("invalid footer stored messages")
	}
	fields := footerFields()
	fields["content"] = []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "Synthetic"}}
	if w := f.request(validPayload(t, fields)); w.Code != http.StatusBadRequest || storage.CountTotal() != 0 {
		t.Fatal("unsupported content encoding accepted a footer")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_footer_capture BEFORE INSERT ON mailbox_data WHEN (SELECT COUNT(*) FROM mailbox_data) > 0 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := f.request(validPayload(t, footerFields())); w.Code != http.StatusInternalServerError || storage.CountTotal() != 0 {
		t.Fatal("storage failure did not roll back the footer batch")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_footer_capture`); err != nil {
		t.Fatal(err)
	}
	if w := f.request(validPayload(t, footerFields())); w.Code != http.StatusAccepted || storage.CountTotal() != 2 {
		t.Fatal("valid footer retry failed after storage recovery")
	}
}

func TestMailFooterMarkupAndBudget(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`<html><body><!-- </body> --><p>Hi</p></body></html>`, `<html><body><!-- </body> --><p>Hi</p><footer>F</footer></body></html>`},
		{`<HTML><BODY><script>const x = "</body>";</script></BODY></HTML>`, `<HTML><BODY><script>const x = "</body>";</script><footer>F</footer></BODY></HTML>`},
		{`<p>Fragment</p>`, `<p>Fragment</p><footer>F</footer>`},
	} {
		if got := insertHTMLFooter(tc.source, "<footer>F</footer>"); got != tc.want {
			t.Fatalf("footer was inserted at the wrong HTML boundary: %q", got)
		}
	}
	f := newScheduledJSONFixture(t, "local")
	fields := footerFields()
	recipients := make([]map[string]string, 520)
	for i := range recipients {
		recipients[i] = map[string]string{"email": fmt.Sprintf("recipient-%d@example.test", i)}
	}
	fields["personalizations"] = []map[string]any{{"to": recipients}}
	fields["content"] = []map[string]string{{"type": "text/plain", "value": "body"}}
	fields["mail_settings"] = map[string]any{"footer": map[string]any{"enable": true, "text": strings.Repeat("x", 64<<10)}}
	if w := f.request(validPayload(t, fields)); w.Code != http.StatusRequestEntityTooLarge || storage.CountTotal() != 0 {
		t.Fatalf("expanded footer returned %d or stored a partial batch", w.Code)
	}
	fields["personalizations"] = []map[string]any{{"to": recipients[:1]}}
	if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted || storage.CountTotal() != 1 {
		t.Fatalf("footer at the size limit returned %d", w.Code)
	}
	for _, setting := range []map[string]any{{}, {"enable": true}, {"text": "disabled without enable"}} {
		fields["mail_settings"] = map[string]any{"footer": setting}
		if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted {
			t.Fatalf("optional footer setting returned %d", w.Code)
		}
	}
}

func TestScheduledMailFooter(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	fields := footerFields()
	fields["send_at"] = time.Now().Add(time.Hour).Unix()
	if w := f.request(validPayload(t, fields)); w.Code != http.StatusAccepted || storage.CountTotal() != 0 {
		t.Fatal("footer request did not enter the local queue")
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 1 {
		t.Fatal("scheduled footer batch missing")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), queued[0].ID); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for len(f.messages(t)) != 2 {
		if time.Now().After(deadline) {
			t.Fatal("scheduled footer batch did not release")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, item := range f.messages(t) {
		message, err := storage.GetMessage(item.ID)
		if err != nil || !strings.Contains(message.Text, "Footer -name-") || !strings.Contains(message.HTML, "تذييل -name-") {
			t.Fatal("released message lost its footer")
		}
	}
}
