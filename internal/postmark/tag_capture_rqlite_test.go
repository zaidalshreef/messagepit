package postmark

import (
	"bytes"
	"database/sql"
	"encoding/json"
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

func TestPostmarkRqliteApplicationTags(t *testing.T) {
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
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = target.String(), config.DBTenantID("postmark_tag_rqlite"), false, false, 0
	config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = "", true, true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if err := storage.DeleteAllMessages(); err != nil {
		t.Fatal(err)
	}
	request := func(tag string) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(map[string]any{"From": "sender@example.test", "To": "recipient@example.test", "Subject": "Synthetic", "TextBody": "Body", "Tag": tag})
		r := httptest.NewRequest(http.MethodPost, "/email", bytes.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		return w
	}
	for _, tag := range []string{"Case", "case", "مرحبا / <literal>"} {
		if w := request(tag); w.Code != http.StatusOK {
			t.Fatalf("rqlite tagged request returned %d", w.Code)
		}
	}
	messages, err := storage.List(0, 0, 10)
	if err != nil || len(messages) != 3 {
		t.Fatal("rqlite tagged captures were lost")
	}
	for _, tag := range []string{"Case", "case", "مرحبا / <literal>"} {
		found := false
		for _, message := range messages {
			found = found || slices.Contains(message.Tags, tag)
		}
		if !found {
			t.Fatal("rqlite did not preserve a literal tag")
		}
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER postmark_tag_rqlite_fail BEFORE INSERT ON postmark_tag_rqlite_message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := request("rollback"); w.Code != http.StatusInternalServerError {
		t.Fatalf("rqlite failed tag returned %d", w.Code)
	}
	if count := storage.CountTotal(); count != 3 {
		t.Fatal("rqlite failed tag left a partial capture")
	}
	var orphan int
	if err := db.QueryRow(`SELECT COUNT(*) FROM postmark_tag_rqlite_tags WHERE Name='rollback'`).Scan(&orphan); err != nil || orphan != 0 {
		t.Fatal("rqlite failed tag left an orphan")
	}
	if _, err := db.Exec(`DROP TRIGGER postmark_tag_rqlite_fail`); err != nil {
		t.Fatal(err)
	}
	if w := request("rollback"); w.Code != http.StatusOK {
		t.Fatal("rqlite tagged request did not recover")
	}
}
