package mailgun

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRqliteMailgunApplicationTags(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_TAG_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLog, oldPlus := config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = oldKey, oldLog, oldPlus
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = target.String(), config.DBTenantID("mailgun_tag_rqlite"), false, false, 0
	config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = "", true, true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if err := storage.DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	send := func(mimeMessage bool, tags ...string) *httptest.ResponseRecorder {
		t.Helper()
		handler := CreateMessage
		fields := []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
		if mimeMessage {
			handler = CreateMIMEMessage
			fields = []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
		}
		for _, tag := range tags {
			fields = append(fields, textField("o:tag", tag))
		}
		body, contentType := testMultipart(t, fields)
		r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	for _, mimeMessage := range []bool{false, true} {
		if w := send(mimeMessage, "Case", "case", "مرحبا / <literal>"); w.Code != http.StatusOK {
			t.Fatalf("rqlite tag request returned %d", w.Code)
		}
	}
	messages, err := storage.List(0, 0, 10)
	if err != nil || len(messages) != 2 {
		t.Fatal("rqlite tagged captures were lost")
	}
	for _, message := range messages {
		if len(message.Tags) != 3 || !slices.Contains(message.Tags, "Case") || !slices.Contains(message.Tags, "case") || !slices.Contains(message.Tags, "مرحبا / <literal>") {
			t.Fatal("rqlite changed application tags")
		}
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER mailgun_tag_rqlite_fail BEFORE INSERT ON mailgun_tag_rqlite_message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	for _, mimeMessage := range []bool{false, true} {
		if w := send(mimeMessage, "rollback-tag"); w.Code != http.StatusInternalServerError || storage.CountTotal() != 2 {
			t.Fatal("failed rqlite tag request left a partial capture")
		}
	}
	var orphan int
	if err := db.QueryRow(`SELECT COUNT(*) FROM mailgun_tag_rqlite_tags WHERE Name='rollback-tag'`).Scan(&orphan); err != nil || orphan != 0 {
		t.Fatal("failed rqlite tag request left an orphan tag")
	}
	if _, err := db.Exec(`DROP TRIGGER mailgun_tag_rqlite_fail`); err != nil {
		t.Fatal(err)
	}
	for _, mimeMessage := range []bool{false, true} {
		if w := send(mimeMessage, "rollback-tag"); w.Code != http.StatusOK {
			t.Fatal("rqlite tag request did not recover")
		}
	}
	if storage.CountTotal() != 4 {
		t.Fatal("rqlite retry did not capture both messages")
	}
	t.Run("recipient_batch", func(t *testing.T) {
		fields := []testField{
			textField("from", "sender@example.test"), textField("to", "one@example.test, two@example.test"),
			textField("subject", "Batch %recipient.name%"), textField("text", "Hello %recipient.name%"),
			textField("recipient-variables", `{"one@example.test":{"name":"One"},"two@example.test":{"name":"Two"}}`),
			textField("v:name", "%recipient.name%"), textField("o:tag", "batch"),
		}
		batch := func() *httptest.ResponseRecorder {
			body, contentType := testMultipart(t, fields)
			r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
			r.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			CreateMessage(w, r)
			return w
		}
		if w := batch(); w.Code != http.StatusOK || storage.CountTotal() != 6 {
			t.Fatal("rqlite did not capture both recipients")
		}
		items, err := storage.List(0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, item := range items {
			if item.Subject != "Batch One" && item.Subject != "Batch Two" {
				continue
			}
			message, err := storage.ReadMessage(item.ID)
			if err != nil || len(message.To) != 1 || message.CaptureMetadata["name"] != item.Subject[len("Batch "):] || !slices.Contains(message.Tags, "batch") {
				t.Fatal("rqlite personalized capture was incorrect")
			}
			found++
		}
		if found != 2 {
			t.Fatal("rqlite personalized captures missing")
		}
		if _, err := db.Exec(`CREATE TRIGGER fail_rqlite_recipient BEFORE INSERT ON mailgun_tag_rqlite_mailbox WHEN (SELECT COUNT(*) FROM mailgun_tag_rqlite_mailbox) >= 7 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS fail_rqlite_recipient`)
		if w := batch(); w.Code != http.StatusInternalServerError || storage.CountTotal() != 7 {
			t.Fatal("rqlite standalone partial-failure behavior changed")
		}
		if _, err := db.Exec(`DROP TRIGGER fail_rqlite_recipient`); err != nil {
			t.Fatal(err)
		}
		if w := batch(); w.Code != http.StatusOK || storage.CountTotal() != 9 {
			t.Fatal("rqlite personalized capture did not recover")
		}
	})
	t.Run("mime_recipient_batch", func(t *testing.T) {
		raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: MIME %recipient.name%\r\nX-Mailgun-Variables: {\"name\":\"%recipient.name%\"}\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.name%"
		fields := []testField{
			textField("to", "one@example.test, two@example.test"), {name: "message", data: []byte(raw)},
			textField("recipient-variables", `{"one@example.test":{"name":"One"},"two@example.test":{"name":"Two"}}`),
			textField("v:source", "mime-rqlite"),
		}
		batch := func() *httptest.ResponseRecorder {
			body, contentType := testMultipart(t, fields)
			r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages.mime", bytes.NewReader(body))
			r.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			CreateMIMEMessage(w, r)
			return w
		}
		if w := batch(); w.Code != http.StatusOK || storage.CountTotal() != 11 {
			t.Fatal("rqlite did not capture both MIME recipients")
		}
		items, err := storage.List(0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, item := range items {
			if item.Subject != "MIME One" && item.Subject != "MIME Two" {
				continue
			}
			message, err := storage.ReadMessage(item.ID)
			if err != nil || len(message.To) != 1 || message.Text != "Hello "+item.Subject[len("MIME "):] || message.CaptureMetadata["name"] != item.Subject[len("MIME "):] || message.CaptureMetadata["source"] != "mime-rqlite" {
				t.Fatal("rqlite personalized MIME capture was incorrect")
			}
			found++
		}
		if found != 2 {
			t.Fatal("rqlite personalized MIME captures missing")
		}
		if _, err := db.Exec(`CREATE TRIGGER fail_rqlite_mime_recipient BEFORE INSERT ON mailgun_tag_rqlite_mailbox WHEN (SELECT COUNT(*) FROM mailgun_tag_rqlite_mailbox) >= 12 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS fail_rqlite_mime_recipient`)
		if w := batch(); w.Code != http.StatusInternalServerError || storage.CountTotal() != 12 {
			t.Fatal("rqlite MIME partial-failure behavior changed")
		}
		if _, err := db.Exec(`DROP TRIGGER fail_rqlite_mime_recipient`); err != nil {
			t.Fatal(err)
		}
		if w := batch(); w.Code != http.StatusOK || storage.CountTotal() != 14 {
			t.Fatal("rqlite MIME capture did not recover")
		}
	})
}
