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
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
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
}
