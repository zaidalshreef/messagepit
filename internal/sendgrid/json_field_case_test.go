package sendgrid

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestUnicodeFoldedDuplicateRequestFieldsAreRejected(t *testing.T) {
	const prefix = `{"from":{"email":"sender@example.test"},"subject":"Original",`
	const suffix = `"content":[{"type":"text/plain","value":"Synthetic"}]}`
	cases := map[string]string{
		"root subject":            prefix + `"ſubject":"override","personalizations":[{"to":[{"email":"one@example.test"}]}],` + suffix,
		"escaped root subject":    prefix + `"\u017fubject":"override","personalizations":[{"to":[{"email":"one@example.test"}]}],` + suffix,
		"personalization subject": prefix + `"personalizations":[{"to":[{"email":"one@example.test"}]},{"to":[{"email":"two@example.test"}],"subject":"First","ſubject":"override"}],` + suffix,
		"sandbox setting":         prefix + `"personalizations":[{"to":[{"email":"one@example.test"}]}],"mail_settings":{"sandbox_mode":{"enable":true},"ſandbox_mode":{"enable":false}},` + suffix,
	}
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			for name, payload := range cases {
				t.Run(name, func(t *testing.T) {
					before := len(f.messages(t))
					w := f.request(payload)
					if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "override") {
						t.Errorf("ambiguous request returned %d", w.Code)
					}
					if got := len(f.messages(t)); got != before {
						t.Errorf("ambiguous request created %d capture(s)", got-before)
					}
				})
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized := f
				unauthorized.secret = viewer
				if w := unauthorized.request(cases["sandbox setting"]); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer request returned %d", w.Code)
				}
			}
			before := len(f.messages(t))
			sandbox := prefix + `"personalizations":[{"to":[{"email":"one@example.test"}]}],"mail_settings":{"sandbox_mode":{"enable":true}},` + suffix
			if w := f.request(sandbox); w.Code != http.StatusOK || len(f.messages(t)) != before {
				t.Fatal("valid sandbox request did not remain validation-only")
			}
			valid := `{"from":{"email":"sender@example.test"},"subject":"مرحبا","personalizations":[{"to":[{"email":"one@example.test"}]}],"content":[{"type":"text/plain","value":"أهلاً"}],"custom_args":{"σ":"one","ς":"two","key":"one","KEY":"two"}}`
			if w := f.request(valid); w.Code != http.StatusAccepted {
				t.Fatalf("valid request after rejection returned %d", w.Code)
			}
			messages := f.messages(t)
			if len(messages) != before+1 {
				t.Fatal("valid retry did not create one capture")
			}
			var found bool
			for _, item := range messages {
				if item.Subject != "مرحبا" {
					continue
				}
				message, err := storage.ReadMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if strings.TrimSpace(message.Text) != "أهلاً" || message.CaptureMetadata["σ"] != "one" || message.CaptureMetadata["ς"] != "two" || message.CaptureMetadata["key"] != "one" || message.CaptureMetadata["KEY"] != "two" {
					t.Fatalf("ordinary Unicode content or case-sensitive application data changed: %q %#v", message.Text, message.CaptureMetadata)
				}
				found = true
			}
			if !found {
				t.Fatal("Arabic message was not captured")
			}
			if f.other != "" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("captures crossed the environment boundary")
				}
			}
		})
	}
}

func TestTemplateDataKeepsCaseSensitiveKeys(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer})
	template, err := storage.CreateEmailTemplate(actor, f.environment, storage.EmailTemplate{Name: "Case", Subject: "{{key}}/{{KEY}}", Text: "Synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{
		"from": map[string]string{"email": "sender@example.test"}, "template_id": template.ID,
		"personalizations": []map[string]any{{"to": []map[string]string{{"email": "one@example.test"}}, "dynamic_template_data": map[string]string{"key": "one", "KEY": "two", "σ": "three", "ς": "four"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := f.request(string(payload)); w.Code != http.StatusAccepted {
		t.Fatalf("case-sensitive template data returned %d", w.Code)
	}
	items := f.messages(t)
	if len(items) != 1 || items[0].Subject != "one/two" {
		t.Fatal("template data names no longer retain their original case")
	}
}
