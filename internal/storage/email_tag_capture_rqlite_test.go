package storage

import (
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteApplicationTagCaptureAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_TAG_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldPlus := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TagsDisablePlus = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldPlus
	})
	config.LocalAuth, config.OpenWorkspace, config.TagsDisablePlus = false, false, false
	setup("tag_capture_rqlite")
	defer Close()
	body := []byte("From: a@example.test\r\nTo: b+autotag@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	var lastID string
	for _, tag := range []string{"Case", "case", "مرحبا / <literal>"} {
		id, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Tags: []string{tag}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		message, err := GetMessage(id)
		if err != nil || !slices.Contains(message.Tags, tag) || !slices.Contains(message.Tags, "autotag") {
			t.Fatal("rqlite changed application or automatic tags")
		}
		lastID = id
	}
	if _, err := SetMessageTags(lastID, []string{"مرحبا / <literal>", "autotag", "New! tag"}); err != nil {
		t.Fatal(err)
	}
	lastMessage, err := GetMessage(lastID)
	if err != nil || !slices.Contains(lastMessage.Tags, "مرحبا / <literal>") || !slices.Contains(lastMessage.Tags, "New tag") {
		t.Fatal("rqlite legacy edit changed a captured literal tag")
	}
	var beforeLinks, beforeTags int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tag_capture_rqlite_message_tags`).Scan(&beforeLinks); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM tag_capture_rqlite_tags`).Scan(&beforeTags); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_rqlite_capture_tag BEFORE INSERT ON tag_capture_rqlite_message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Tags: []string{"failed-tag"}}, nil); err == nil {
		t.Fatal("rqlite accepted a failed tag link")
	}
	var afterLinks, afterTags int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tag_capture_rqlite_message_tags`).Scan(&afterLinks); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM tag_capture_rqlite_tags`).Scan(&afterTags); err != nil {
		t.Fatal(err)
	}
	if CountTotal() != 3 || beforeLinks != afterLinks || beforeTags != afterTags {
		t.Fatal("failed rqlite tag capture left partial data")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_rqlite_capture_tag`); err != nil {
		t.Fatal(err)
	}
	id, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Tags: []string{"failed-tag"}}, nil)
	if err != nil {
		t.Fatalf("rqlite retry failed: %v", err)
	}
	message, err := GetMessage(id)
	if err != nil || !slices.Contains(message.Tags, "failed-tag") {
		t.Fatal("rqlite retry did not retain the tag")
	}
}
