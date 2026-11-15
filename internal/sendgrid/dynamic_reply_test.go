package sendgrid

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func dynamicReplyFixture(t *testing.T, mode string) (scheduledJSONFixture, storage.EmailTemplate) {
	t.Helper()
	f := newScheduledJSONFixture(t, mode)
	template, err := storage.CreateEmailTemplate(suppressionActor(f), f.environment, storage.EmailTemplate{
		Name: "Reply test", Subject: "Hello {{name}}", Text: "Body for {{name}}",
	})
	if err != nil {
		t.Fatal(err)
	}
	return f, template
}

func dynamicReplyPayload(templateID string) map[string]any {
	return map[string]any{
		"from": map[string]string{"email": "sender@example.test"}, "template_id": templateID,
		"reply_to_list": []map[string]string{{"email": "{{reply1}}", "name": "{{name}}"}, {"email": "{{reply2}}", "name": "Team"}},
		"personalizations": []map[string]any{
			{"to": []map[string]string{{"email": "first@example.test"}}, "dynamic_template_data": map[string]any{"name": "علي", "reply1": "User@example.test", "reply2": "user@EXAMPLE.test"}},
			{"to": []map[string]string{{"email": "second@example.test"}}, "dynamic_template_data": map[string]any{"name": "بدر", "reply1": "userσ@example.test", "reply2": "userς@EXAMPLE.test"}},
		},
	}
}

func dynamicReplyBody(t *testing.T, payload map[string]any) string {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestDynamicReplyPersonalizations(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		for _, single := range []bool{false, true} {
			label := "list"
			if single {
				label = "single"
			}
			t.Run(mode+"/"+label, func(t *testing.T) {
				f, template := dynamicReplyFixture(t, mode)
				payload := dynamicReplyPayload(template.ID)
				if single {
					payload["reply_to"] = payload["reply_to_list"].([]map[string]string)[0]
					delete(payload, "reply_to_list")
				}
				body := dynamicReplyBody(t, payload)
				other := f
				other.environment = f.other
				if mode == "local" {
					_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					viewerRequest := f
					viewerRequest.secret = viewer
					if response := viewerRequest.request(body); response.Code != http.StatusUnauthorized {
						t.Fatalf("viewer sent template: %d", response.Code)
					}
					_, other.secret, err = storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
				if response := other.request(body); response.Code != http.StatusBadRequest {
					t.Fatalf("other environment used template: %d", response.Code)
				}
				if response := f.request(body); response.Code != http.StatusAccepted {
					t.Fatalf("dynamic reply returned %d: %s", response.Code, response.Body.String())
				}
				messages := f.messages(t)
				if len(messages) != 2 {
					t.Fatalf("expected two captures, got %d", len(messages))
				}
				for _, summary := range messages {
					name, first, second := "علي", "User@example.test", "user@EXAMPLE.test"
					if summary.To[0].Address == "second@example.test" {
						name, first, second = "بدر", "userσ@example.test", "userς@EXAMPLE.test"
					}
					wantCount := 2
					if single {
						wantCount = 1
					}
					if len(summary.ReplyTo) != wantCount || summary.ReplyTo[0].Address != first || summary.ReplyTo[0].Name != name {
						t.Fatalf("wrong personalized reply-to: %#v", summary.ReplyTo)
					}
					if !single && (summary.ReplyTo[1].Address != second || summary.ReplyTo[1].Name != "Team") {
						t.Fatalf("wrong second reply-to: %#v", summary.ReplyTo[1])
					}
					message, err := storage.GetMessage(summary.ID)
					if err != nil || summary.Subject != "Hello "+name || !strings.Contains(message.Text, "Body for "+name) {
						t.Fatal("reply rendering affected the personalized body")
					}
				}
			})
		}
	}
}

func TestDynamicReplyRejectsWholeBatch(t *testing.T) {
	f, template := dynamicReplyFixture(t, "local")
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing", func(p map[string]any) {
			delete(p["personalizations"].([]map[string]any)[1]["dynamic_template_data"].(map[string]any), "reply1")
		}},
		{"invalid address", func(p map[string]any) {
			p["personalizations"].([]map[string]any)[1]["dynamic_template_data"].(map[string]any)["reply1"] = "synthetic-secret"
		}},
		{"address injection", func(p map[string]any) {
			p["personalizations"].([]map[string]any)[1]["dynamic_template_data"].(map[string]any)["reply1"] = "reply@example.test\r\nBcc: synthetic-secret"
		}},
		{"name injection", func(p map[string]any) {
			p["reply_to_list"].([]map[string]string)[0]["name"] = "{{replyName}}"
			models := p["personalizations"].([]map[string]any)
			models[0]["dynamic_template_data"].(map[string]any)["replyName"] = "Alice"
			models[1]["dynamic_template_data"].(map[string]any)["replyName"] = "bad\r\nBcc: synthetic-secret"
		}},
		{"malformed syntax", func(p map[string]any) { p["reply_to_list"].([]map[string]string)[0]["name"] = "{{#name}}" }},
		{"partial", func(p map[string]any) { p["reply_to_list"].([]map[string]string)[0]["name"] = "{{>synthetic-secret}}" }},
		{"invalid loop model", func(p map[string]any) {
			p["reply_to_list"].([]map[string]string)[0]["name"] = "{{#each reply1}}{{this}}{{/each}}"
		}},
		{"duplicate unicode mailbox", func(p map[string]any) {
			model := p["personalizations"].([]map[string]any)[1]["dynamic_template_data"].(map[string]any)
			model["reply1"], model["reply2"] = "userσ@example.test", "userσ@EXAMPLE.test"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, scheduled := range []bool{false, true} {
				payload := dynamicReplyPayload(template.ID)
				test.mutate(payload)
				if scheduled {
					payload["send_at"] = time.Now().Add(time.Hour).Unix()
				}
				response := f.request(dynamicReplyBody(t, payload))
				if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), "synthetic-secret") {
					t.Fatalf("invalid request returned %d: %s", response.Code, response.Body.String())
				}
				queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
				if err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
					t.Fatal("invalid batch left captures or scheduled messages")
				}
			}
		})
	}
	if response := f.request(dynamicReplyBody(t, dynamicReplyPayload(template.ID))); response.Code != http.StatusAccepted || len(f.messages(t)) != 2 {
		t.Fatal("valid retry did not capture both personalizations")
	}
}

func TestDynamicReplyScheduledSnapshotSurvivesReopen(t *testing.T) {
	f, template := dynamicReplyFixture(t, "local")
	payload := dynamicReplyPayload(template.ID)
	payload["send_at"] = time.Now().Add(time.Hour).Unix()
	if response := f.request(dynamicReplyBody(t, payload)); response.Code != http.StatusAccepted {
		t.Fatalf("scheduled request returned %d: %s", response.Code, response.Body.String())
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 1 || queued[0].Count != 2 || len(f.messages(t)) != 0 {
		t.Fatal("personalized batch was not queued")
	}
	if _, err := storage.UpdateEmailTemplate(suppressionActor(f), f.environment, template.ID, template.Revision, storage.EmailTemplate{Name: "Changed", Subject: "Changed", Text: "Changed"}); err != nil {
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
	var data string
	if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE ID = ?`, queued[0].ID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	var snapshot struct{ Captures []struct{ Body []byte } }
	if err := json.Unmarshal([]byte(data), &snapshot); err != nil || len(snapshot.Captures) != 2 {
		t.Fatal("queued captures did not survive reopening")
	}
	want := map[string]string{"User@example.test": "علي", "userσ@example.test": "بدر"}
	for _, capture := range snapshot.Captures {
		message, err := mail.ReadMessage(bytes.NewReader(capture.Body))
		if err != nil {
			t.Fatal(err)
		}
		addresses, err := message.Header.AddressList("Reply-To")
		if err != nil || len(addresses) != 2 || want[addresses[0].Address] != addresses[0].Name || addresses[0].Name == "" {
			t.Fatal("queued MIME lost its personalized reply-to")
		}
		delete(want, addresses[0].Address)
		if !strings.Contains(string(capture.Body), "Body for ") || strings.Contains(string(capture.Body), "Changed") {
			t.Fatal("queued MIME did not preserve its rendered template")
		}
	}
	if len(want) != 0 {
		t.Fatal("a personalized reply was missing from the queue")
	}
}

func TestDynamicReplyExpansionRespectsBatchLimit(t *testing.T) {
	f, template := dynamicReplyFixture(t, "open")
	recipients := make([]map[string]string, 1000)
	for i := range recipients {
		recipients[i] = map[string]string{"email": fmt.Sprintf("recipient%d@example.test", i)}
	}
	payload := map[string]any{
		"from": map[string]string{"email": "sender@example.test"}, "template_id": template.ID,
		"reply_to":         map[string]string{"email": strings.Repeat("{{value}}", 10) + "@example.test"},
		"personalizations": []map[string]any{{"to": recipients, "dynamic_template_data": map[string]any{"name": "Ali", "value": strings.Repeat("a", 4096)}}},
	}
	response := f.request(dynamicReplyBody(t, payload))
	if response.Code != http.StatusRequestEntityTooLarge || len(f.messages(t)) != 0 {
		t.Fatalf("oversized expansion returned %d and captured messages", response.Code)
	}
}
