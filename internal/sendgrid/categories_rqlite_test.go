package sendgrid

import (
	"database/sql"
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRqliteSendGridCategories(t *testing.T) {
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
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = target.String(), config.DBTenantID("sendgrid_category_rqlite"), false, false, 0
	config.TagsDisablePlus = true
	setup()
	defer storage.Close()
	send := func(categories []string) int {
		return makeRequest(t, validPayload(t, map[string]any{"categories": categories}), "").Code
	}
	tags := []string{"Case", "case", "مرحبا / <literal>"}
	if code := send(tags); code != http.StatusAccepted {
		t.Fatalf("rqlite category request returned %d", code)
	}
	messages := listMessages(t)
	if len(messages) != 1 || len(messages[0].Tags) != len(tags) {
		t.Fatal("rqlite capture did not retain its categories")
	}
	for _, tag := range tags {
		if !slices.Contains(messages[0].Tags, tag) {
			t.Fatal("rqlite changed a category")
		}
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_sendgrid_category BEFORE INSERT ON sendgrid_category_rqlite_message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if code := send([]string{"retry-category"}); code != http.StatusInternalServerError || storage.CountTotal() != 1 {
		t.Fatal("failed rqlite category capture left partial data")
	}
	var orphan int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sendgrid_category_rqlite_tags WHERE Name = 'retry-category'`).Scan(&orphan); err != nil || orphan != 0 {
		t.Fatal("failed rqlite category capture left an orphan tag")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_sendgrid_category`); err != nil {
		t.Fatal(err)
	}
	if code := send([]string{"retry-category"}); code != http.StatusAccepted || storage.CountTotal() != 2 {
		t.Fatal("rqlite category capture did not recover")
	}
}
