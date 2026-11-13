package storage

import (
	"net/url"
	"os"
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteLiteralTagMigrationAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_TAG_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("tag_identity_rqlite")
	defer Close()
	body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Existing\r\n\r\nSynthetic")
	id, err := Store(&body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(id, []string{"Existing"}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DROP INDEX tag_identity_rqlite_idx_tag_legacy_exact`,
		`CREATE UNIQUE INDEX tag_identity_rqlite_idx_tag_name ON tag_identity_rqlite_tags (Name)`,
		`DELETE FROM tag_identity_rqlite_schemas WHERE Version = '4.17.0'`,
		`CREATE TRIGGER tag_identity_rqlite_reject_marker BEFORE INSERT ON tag_identity_rqlite_schemas WHEN NEW.Version = '4.17.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected marker")
	}
	var oldIndex, newIndex, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='tag_identity_rqlite_idx_tag_name'`).Scan(&oldIndex); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='tag_identity_rqlite_idx_tag_legacy_exact'`).Scan(&newIndex); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM tag_identity_rqlite_schemas WHERE Version='4.17.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if oldIndex != 1 || newIndex != 0 || markers != 0 {
		t.Fatal("failed migration changed the index or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER tag_identity_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration retry failed: %v", err)
	}
	message, err := GetMessage(id)
	if err != nil || !reflect.DeepEqual(message.Tags, []string{"Existing"}) {
		t.Fatal("migration changed an existing tag")
	}
	if _, err := db.Exec(`INSERT INTO tag_identity_rqlite_tags (Name, EnvironmentID) VALUES ('existing', '')`); err != nil {
		t.Fatal("literal tag names cannot coexist")
	}
	if tags := GetAllTags(); !reflect.DeepEqual(tags, []string{"Existing", "existing"}) {
		t.Fatal("literal names were collapsed in the standalone tag list")
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("repeated migration failed: %v", err)
	}
}
