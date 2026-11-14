package mailgun

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMIMEVariableMetadataModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: one@example.test\r\n" +
				"X-Mailgun-Variables: {\"header\":\"mimemetadata-marker\",\r\n \"number\":123}\r\n" +
				"X-Mailgun-Variables: {\"bool\":true}\r\n\r\nSynthetic body"
			fields := []testField{textField("to", "one@example.test"), {name: "message", data: []byte(raw)}, textField("v:form", "form-marker")}
			if mode == "local" && requestPersonalizedMIME(t, h, fields, h.env, h.viewer).Code != http.StatusUnauthorized {
				t.Fatal("viewer submitted MIME metadata")
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("MIME metadata returned %d", w.Code)
			}
			items := batchCaptures(t, h)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.CaptureMetadataUnavailable || message.CaptureMetadata["header"] != "mimemetadata-marker" || message.CaptureMetadata["number"] != "123" || message.CaptureMetadata["bool"] != "true" || message.CaptureMetadata["form"] != "form-marker" {
				t.Fatal("MIME form and header metadata was not captured")
			}
			stored, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(stored), "\"header\":\"mimemetadata-marker\",") || !strings.Contains(string(stored), "\"form\":\"form-marker\"") {
				t.Fatal("original or generated metadata header was lost")
			}
			var found []storage.MessageSummary
			if mode == "standalone" {
				found, _, err = storage.Search("mimemetadata-marker", "", 0, 0, 10)
			} else {
				found, _, err = storage.SearchEnvironmentMessages(h.env, "mimemetadata-marker", "", 0, 0, 10)
			}
			if err != nil || len(found) != 1 || found[0].ID != items[0].ID {
				t.Fatal("MIME metadata was not searchable")
			}
			if mode != "standalone" {
				other, _, err := storage.SearchEnvironmentMessages(h.other, "mimemetadata-marker", "", 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("MIME metadata crossed environments")
				}
			}
			for _, bad := range []string{
				"X-Mailgun-Variables: {\"bad\":\r\n",
				"X-Mailgun-Variables: {\"form\":\"conflict\"}\r\n",
				"X-Mailgun-Variables: {\"x\":1,\"x\":2}\r\n",
			} {
				known := make(map[string]bool)
				for _, item := range batchCaptures(t, h) {
					known[item.ID] = true
				}
				invalid := "From: sender@example.test\r\nTo: one@example.test\r\n" + bad + "\r\nSynthetic"
				badFields := []testField{textField("to", "one@example.test"), {name: "message", data: []byte(invalid)}, textField("v:form", "form-marker")}
				if w := requestPersonalizedMIME(t, h, badFields, h.env, h.writer); w.Code != http.StatusOK {
					t.Fatal("invalid header rejected an otherwise valid MIME message")
				}
				id := ""
				for _, item := range batchCaptures(t, h) {
					if !known[item.ID] {
						id = item.ID
					}
				}
				if id == "" {
					t.Fatal("invalid-header message was not captured")
				}
				badMessage, err := storage.ReadMessage(id)
				if err != nil || !badMessage.CaptureMetadataUnavailable || len(badMessage.CaptureMetadata) != 0 {
					t.Fatal("invalid header metadata was represented as complete")
				}
				stored, err := storage.GetMessageRaw(id)
				if err != nil || !strings.Contains(string(stored), bad) {
					t.Fatal("invalid original header was not retained")
				}
			}
			count := len(batchCaptures(t, h))
			for _, bad := range [][]testField{
				append(append([]testField{}, fields...), textField("v:form", "duplicate")),
				append(append([]testField{}, fields...), textField("v:", "missing-key")),
				append(append([]testField{}, fields...), textField("v:invalid", "bad\nvalue")),
				append(append([]testField{}, fields...), testField{name: "v:file", filename: "fixture.txt", data: []byte("bad")}),
				append(append([]testField{}, fields...), textField("v:large", strings.Repeat("x", 950))),
			} {
				if w := requestPersonalizedMIME(t, h, bad, h.env, h.writer); w.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != count {
					t.Fatal("invalid form variables were stored")
				}
			}
		})
	}
}

func TestMIMEVariableMetadataInvalidExpansion(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Synthetic\r\n\r\nBody"
			for _, invalid := range []string{"bad\r\nBcc: hidden@example.test", strings.Repeat("x", 1000)} {
				variables, err := json.Marshal(map[string]map[string]string{
					"one@example.test": {"id": "safe"}, "two@example.test": {"id": invalid},
				})
				if err != nil {
					t.Fatal(err)
				}
				fields := []testField{textField("to", "one@example.test, two@example.test"), {name: "message", data: []byte(raw)}, textField("recipient-variables", string(variables)), textField("v:id", "%recipient.id%")}
				if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusBadRequest || len(batchCaptures(t, h)) != 0 {
					t.Fatal("invalid expanded metadata was captured")
				}
			}
		})
	}
}

func TestMIMEVariableMetadataUnrepresentableEncodedHeader(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: one@example.test\r\n" +
		"X-Mailgun-Variables: {\"value\":\"=?unknown-charset?Q?test?=\"}\r\n\r\nSynthetic"
	fields := []testField{textField("to", "one@example.test"), {name: "message", data: []byte(raw)}, textField("recipient-variables", `{}`)}
	if w := requestPersonalizedMIME(t, h, fields, h.env, ""); w.Code != http.StatusOK {
		t.Fatalf("unrepresentable metadata rejected a valid message: %d", w.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 1 {
		t.Fatal("valid message was not captured")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
		t.Fatal("unrepresentable metadata was not reported")
	}
	stored, err := storage.GetMessageRaw(items[0].ID)
	if err != nil || !strings.Contains(string(stored), "=?unknown-charset?Q?test?=") {
		t.Fatal("original unrepresentable header was not retained")
	}
}

func TestMIMEVariableMetadataRollbackAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Synthetic\r\n\r\nBody"
			fields := []testField{textField("to", "one@example.test, two@example.test"), {name: "message", data: []byte(raw)}, textField("recipient-variables", `{"one@example.test":{"id":"first"},"two@example.test":{"id":"second"}}`), textField("v:id", "%recipient.id%")}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_second_variable BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusInternalServerError {
				t.Fatalf("injected failure returned %d", w.Code)
			}
			want := 0
			if mode == "standalone" {
				want = 1
			}
			if len(batchCaptures(t, h)) != want {
				t.Fatal("unexpected partial batch")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_second_variable`); err != nil {
				t.Fatal(err)
			}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK || len(batchCaptures(t, h)) != want+2 {
				t.Fatal("metadata batch did not recover")
			}
			for _, item := range batchCaptures(t, h) {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || message.CaptureMetadata["id"] == "" || message.CaptureMetadataUnavailable {
					t.Fatal("recovered capture lost personalized metadata")
				}
			}
			if mode == "local" {
				if err := storage.RevokeServiceToken(context.Background(), h.env, h.token.ID); err != nil {
					t.Fatal(err)
				}
				if requestPersonalizedMIME(t, h, fields, h.env, h.writer).Code != http.StatusUnauthorized {
					t.Fatal("revoked token submitted metadata batch")
				}
			}
		})
	}
}
