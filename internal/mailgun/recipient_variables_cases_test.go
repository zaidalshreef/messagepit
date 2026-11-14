package mailgun

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/testutil"
)

func recipientBatchFields() []testField {
	return []testField{
		textField("from", "sender@example.test"),
		textField("to", "One <one@example.test>, Two <two@example.test>"),
		textField("subject", "Hello %recipient.name%"),
		textField("text", "Welcome %recipient.name%"),
		textField("recipient-variables", `{"one@example.test":{"name":"One"},"two@example.test":{"name":"Two"}}`),
	}
}

func batchCaptures(t *testing.T, h *templateHarness) []storage.MessageSummary {
	t.Helper()
	var items []storage.MessageSummary
	var err error
	if h.mode == "standalone" {
		items, err = storage.List(0, 0, 0)
	} else {
		items, err = storage.ListEnvironmentMessages(h.env, 0, 0, 0)
	}
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestRecipientVariablesValidationAndScope(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			invalidMaps := []string{
				`null`, `[]`, `{`, `{"one@example.test":null}`,
				`{"one@example.test":[]}`, `{"bad address":{"name":"One"}}`,
				`{"one@example.test":{"name":"One"},"one@example.test":{"name":"Other"}}`,
				`{"one@example.test":{"name":"One"},"ONE@example.test":{"name":"Other"}}`,
				`{"one@example.test":{"name":"One"},"\"one\"@example.test":{"name":"Other"}}`,
				`{"one@example.test":{"name":"One","name":"Other"}}`,
				`{"one@example.test":{"name":"\ud800"}}`,
				`{"one@example.test":{"":"One"}}`,
				`{"one@example.test":{"bad%key":"One"}}`,
				`{"other@example.test":{"name":"Other"}}`,
				`{"one@example.test":{"name":"One"}}`, // Two is missing a referenced value.
				`{"one@example.test":{"name":"One"},"two@example.test":{"name":"bad\r\nBcc: blind@example.test"}}`,
			}
			for i, raw := range invalidMaps {
				fields := recipientBatchFields()
				fields[4] = textField("recipient-variables", raw)
				if response := h.request(fields, h.env, h.writer); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
					t.Fatalf("invalid map %d returned %d or captured a message", i, response.Code)
				}
			}
			duplicate := append(recipientBatchFields(), textField("recipient-variables", `{}`))
			if response := h.request(duplicate, h.env, h.writer); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
				t.Fatal("duplicate field captured a message")
			}
			badHeader := recipientBatchFields()
			badHeader = append(badHeader, textField("h:X-Personal", "%recipient.name%"))
			badHeader[4] = textField("recipient-variables", `{"one@example.test":{"name":"`+strings.Repeat("x", 1000)+`"},"two@example.test":{"name":"Two"}}`)
			if response := h.request(badHeader, h.env, h.writer); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
				t.Fatal("oversized expanded header captured a message")
			}
			if mode == "local" {
				if response := h.request(recipientBatchFields(), h.env, h.viewer); response.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", response.Code)
				}
				if response := h.request(recipientBatchFields(), h.other, h.writer); response.Code != http.StatusOK {
					t.Fatalf("writer scope was overridden: %d", response.Code)
				}
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 0)
				if err != nil || len(other) != 0 || len(batchCaptures(t, h)) != 2 {
					t.Fatal("capture escaped the writer's environment")
				}
			} else if response := h.request(recipientBatchFields(), h.env, h.writer); response.Code != http.StatusOK || len(batchCaptures(t, h)) != 2 {
				t.Fatal("valid batch did not recover")
			}
		})
	}
}

func TestRecipientVariablesMaxBatch(t *testing.T) {
	h := newTemplateHarness(t, "open")
	variables := make(map[string]map[string]string, 1001)
	for i := 0; i < 1000; i++ {
		variables[fmt.Sprintf("person%04d@example.test", i)] = map[string]string{"id": fmt.Sprint(i)}
	}
	raw, err := json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", "%recipient%"),
		textField("subject", "Batch %recipient.id%"), textField("text", "Synthetic"), textField("recipient-variables", string(raw)),
	}
	if response := h.request(fields, h.env, ""); response.Code != http.StatusOK || len(batchCaptures(t, h)) != 1000 {
		t.Fatalf("1,000-recipient batch failed with %d", response.Code)
	}
	variables["overflow@example.test"] = map[string]string{"id": "overflow"}
	raw, err = json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	fields[4] = textField("recipient-variables", string(raw))
	if response := h.request(fields, h.env, ""); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 1000 {
		t.Fatal("over-limit recipient map was captured")
	}
}

func TestRecipientVariablesExpandedLimits(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := recipientBatchFields()
	fields[3] = textField("text", strings.Repeat("%recipient.payload%", 8193))
	fields[4] = textField("recipient-variables", `{"one@example.test":{"name":"One","payload":"`+strings.Repeat("x", 4096)+`"},"two@example.test":{"name":"Two","payload":"x"}}`)
	if response := h.request(fields, h.env, ""); response.Code != http.StatusRequestEntityTooLarge || len(batchCaptures(t, h)) != 0 {
		t.Fatalf("expanded body limit returned %d or left captures", response.Code)
	}
	fields = recipientBatchFields()
	fields[4] = textField("recipient-variables", `{"one@example.test":{"name":"`+strings.Repeat("x", maxRecipientVariablesBytes)+`"}}`)
	if response := h.request(fields, h.env, ""); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
		t.Fatal("oversized recipient map was captured")
	}
	if response := h.request(recipientBatchFields(), h.env, ""); response.Code != http.StatusOK || len(batchCaptures(t, h)) != 2 {
		t.Fatal("batch did not recover after a limit error")
	}
}

func TestRecipientVariablesAttachmentBatchLimit(t *testing.T) {
	h := newTemplateHarness(t, "open")
	addresses := make([]string, 10)
	for i := range addresses {
		addresses[i] = fmt.Sprintf("person%d@example.test", i)
	}
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", strings.Join(addresses, ",")),
		textField("subject", "Static batch"), textField("text", "Synthetic"), textField("recipient-variables", `{}`),
		{name: "attachment", filename: "large.bin", contentType: "application/octet-stream", data: make([]byte, 3<<20)},
	}
	if response := h.request(fields, h.env, ""); response.Code != http.StatusRequestEntityTooLarge || len(batchCaptures(t, h)) != 0 {
		t.Fatalf("expanded attachment limit returned %d or left captures", response.Code)
	}
}

func TestRecipientVariablesAddressMarkerAndTypes(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := []testField{
		textField("from", "sender@example.test"), textField("to", "%recipient%"),
		textField("subject", "Hello %recipient.name%"),
		textField("text", "%recipient_email%|%recipient_name%|%recipient.id%|%recipient.flag%|%recipient.empty%|%recipient.object%|%recipient.literal%"),
		textField("recipient-variables", `{"one@example.test":{"name":"One","id":123,"flag":true,"empty":null,"object":{"x":2},"literal":"%recipient.id%"},"TWO@example.test":{"name":"Two","id":2,"flag":false,"empty":null,"object":[1,2],"literal":"%recipient.id%"}}`),
	}
	if response := h.request(fields, h.env, ""); response.Code != http.StatusOK {
		t.Fatalf("recipient marker returned %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatal("recipient marker did not select both addresses")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("invalid recipient capture")
		}
		if message.To[0].Address == "one@example.test" && !strings.Contains(message.Text, `one@example.test||123|true||{"x":2}|%recipient.id%`) {
			t.Fatalf("unexpected value substitution: %s", message.Text)
		}
		if message.To[0].Address == "TWO@example.test" && !strings.Contains(message.Text, `TWO@example.test||2|false||[1,2]|%recipient.id%`) {
			t.Fatalf("unexpected value substitution: %s", message.Text)
		}
	}
	fields[1] = textField("to", "%recipient%, other@example.test")
	if response := h.request(fields, h.env, ""); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 2 {
		t.Fatal("mixed recipient marker captured a message")
	}
	static := []testField{
		textField("from", "sender@example.test"), textField("to", "one@example.test, two@example.test"),
		textField("subject", "Static batch"), textField("text", "Same content"), textField("recipient-variables", `{}`),
	}
	if response := h.request(static, h.env, ""); response.Code != http.StatusOK || len(batchCaptures(t, h)) != 4 {
		t.Fatal("an empty map did not create separate static captures")
	}
}

func TestRecipientVariablesAddressHeaders(t *testing.T) {
	h := newTemplateHarness(t, "open")
	fields := []testField{
		textField("from", `Sender %recipient.name% <sender@example.test>`),
		textField("to", "To %recipient.name% <one@example.test>, To %recipient.name% <two@example.test>"),
		textField("cc", `Copy %recipient.name% <copy@example.test>`),
		textField("bcc", `Blind %recipient.name% <blind@example.test>`),
		textField("h:Reply-To", `Reply %recipient.name% <reply+%recipient.id%@example.test>`),
		textField("subject", "Personal message"), textField("text", "Synthetic"),
		textField("recipient-variables", `{"one@example.test":{"name":"One","id":1},"two@example.test":{"name":"Two","id":2}}`),
	}
	if response := h.request(fields, h.env, ""); response.Code != http.StatusOK {
		t.Fatalf("personalized address headers returned %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatal("expected two address-personalized captures")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Cc) != 1 || len(message.Bcc) != 1 || len(message.ReplyTo) != 1 {
			t.Fatal("address headers were not captured")
		}
		name, id := "One", "1"
		if message.To[0].Address == "two@example.test" {
			name, id = "Two", "2"
		}
		if message.To[0].Name != "To "+name || message.From.Name != "Sender "+name || message.Cc[0].Name != "Copy "+name || message.Bcc[0].Name != "Blind "+name || message.ReplyTo[0].Name != "Reply "+name || message.ReplyTo[0].Address != "reply+"+id+"@example.test" {
			t.Fatal("address headers were not personalized")
		}
	}
	fields[len(fields)-1] = textField("recipient-variables", `{"one@example.test":{"name":"One","id":1},"two@example.test":{"name":"Two","id":"bad\r\nBcc: hidden@example.test"}}`)
	if response := h.request(fields, h.env, ""); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 2 {
		t.Fatal("unsafe address substitution captured a message")
	}
}

func TestRecipientVariablesLiteralToAddress(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			fields := []testField{
				textField("from", "sender@example.test"), textField("to", "prefix%recipient%@example.test"),
				textField("subject", "Literal address"), textField("text", "Synthetic"),
			}
			if response := h.request(fields, h.env, h.writer); response.Code != http.StatusOK {
				t.Fatalf("ordinary address containing recipient text returned %d", response.Code)
			}
			fields = append(fields, textField("recipient-variables", `{}`))
			if response := h.request(fields, h.env, h.writer); response.Code != http.StatusOK {
				t.Fatalf("personalized request with literal address returned %d", response.Code)
			}
			items := batchCaptures(t, h)
			if len(items) != 2 {
				t.Fatal("literal address captures missing")
			}
			for _, item := range items {
				if len(item.To) != 1 || item.To[0].Address != "prefix%recipient%@example.test" {
					t.Fatal("literal To address changed")
				}
			}
		})
	}
}

func TestRecipientVariablesQuotedAddresses(t *testing.T) {
	h := newTemplateHarness(t, "open")
	variables := map[string]map[string]string{
		`"one local"@example.test`: {"name": "One"},
		`"two,local"@example.test`: {"name": "Two"},
	}
	raw, err := json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	fields := []testField{
		textField("from", `"sender local"@example.test`),
		textField("to", `"one local"@example.test, "two,local"@example.test`),
		textField("cc", `"copy local"@example.test`),
		textField("bcc", `"blind local"@example.test`),
		textField("h:Reply-To", `"reply local"@example.test`),
		textField("subject", "Hello %recipient.name%"), textField("text", "Synthetic"),
		textField("recipient-variables", string(raw)),
	}
	if response := h.request(fields, h.env, ""); response.Code != http.StatusOK {
		t.Fatalf("valid quoted addresses returned %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatal("quoted-address captures missing")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 || len(message.Cc) != 1 || len(message.Bcc) != 1 || len(message.ReplyTo) != 1 || message.From.Address != "sender local@example.test" {
			t.Fatal("quoted address data was not preserved")
		}
	}
	fields[1] = textField("to", "%recipient%")
	if response := h.request(fields, h.env, ""); response.Code != http.StatusOK || len(batchCaptures(t, h)) != 4 {
		t.Fatal("quoted addresses did not work with the recipient selector")
	}
}

func TestRecipientVariablesWithTemplate(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			h.add(storage.EmailTemplate{Name: "Personal", Reference: "personal", Subject: "Welcome %recipient.name% {{city}}", HTML: "<p><strong>%recipient.name%</strong> {{city}}</p>"})
			fields := []testField{
				textField("from", "sender@example.test"), textField("to", "one@example.test, two@example.test"),
				textField("template", "personal"), textField("t:variables", `{"city":"Riyadh"}`), textField("t:text", "yes"),
				textField("recipient-variables", `{"one@example.test":{"name":"<em>One</em>"},"two@example.test":{"name":"Two"}}`),
			}
			if response := h.request(fields, h.env, h.writer); response.Code != http.StatusOK {
				t.Fatalf("template batch returned %d", response.Code)
			}
			items := batchCaptures(t, h)
			if len(items) != 2 {
				t.Fatal("template batch did not create two captures")
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 || !strings.Contains(message.Subject, "Riyadh") || !strings.Contains(message.Text, "Riyadh") {
					t.Fatal("template content was not personalized")
				}
				if message.To[0].Address == "one@example.test" && (!strings.Contains(message.Text, "One") || strings.Contains(message.Text, "<em>")) {
					t.Fatal("plain text was generated before recipient expansion")
				}
			}
			h.add(storage.EmailTemplate{Name: "Large", Reference: "large", Subject: "Large", Text: strings.Repeat("%recipient.payload%", 1100)})
			large := []testField{
				textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("template", "large"),
				textField("recipient-variables", `{"one@example.test":{"payload":"`+strings.Repeat("x", 1024)+`"}}`),
			}
			if response := h.request(large, h.env, h.writer); response.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 2 {
				t.Fatal("recipient expansion bypassed the template output limit")
			}
		})
	}
}

func TestRecipientVariablesFailureAndRecovery(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			db := testutil.OpenSQLiteFixture(t, config.Database, 5*time.Second)
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_second_recipient BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if response := h.request(recipientBatchFields(), h.env, h.writer); response.Code != http.StatusInternalServerError {
				t.Fatalf("storage failure returned %d", response.Code)
			}
			want := 0
			if mode == "standalone" {
				want = 1
			}
			if len(batchCaptures(t, h)) != want {
				t.Fatal("unexpected failure or rollback outcome")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_second_recipient`); err != nil {
				t.Fatal(err)
			}
			if response := h.request(recipientBatchFields(), h.env, h.writer); response.Code != http.StatusOK || len(batchCaptures(t, h)) != want+2 {
				t.Fatal("batch did not recover after storage failure")
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_batch_recipient AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, h.token.ID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if response := h.request(recipientBatchFields(), h.env, h.writer); response.Code != http.StatusUnauthorized || len(batchCaptures(t, h)) != want+2 {
					t.Fatal("revoked credential did not roll back the whole batch")
				}
				if _, err := storage.ActiveServiceToken(context.Background(), h.token.ID); err != nil {
					t.Fatal("revocation was not rolled back")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_batch_recipient`); err != nil {
					t.Fatal(err)
				}
				if response := h.request(recipientBatchFields(), h.env, h.writer); response.Code != http.StatusOK || len(batchCaptures(t, h)) != want+4 {
					t.Fatal("batch did not recover after revocation rollback")
				}
			}
		})
	}
}
