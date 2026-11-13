package storage

import (
	"net/url"
	"os"
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestRqliteTagScopeMigrationAndRecovery(t *testing.T) {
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
	setup("tag_scope_rqlite")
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
		`DROP INDEX tag_scope_rqlite_idx_tag_legacy_exact`,
		`ALTER TABLE tag_scope_rqlite_tags DROP COLUMN EnvironmentID`,
		`CREATE UNIQUE INDEX tag_scope_rqlite_idx_tag_name ON tag_scope_rqlite_tags (Name)`,
		`DELETE FROM tag_scope_rqlite_schemas WHERE Version IN ('4.15.0', '4.17.0')`,
		`CREATE TRIGGER tag_scope_rqlite_reject_marker BEFORE INSERT ON tag_scope_rqlite_schemas WHEN NEW.Version = '4.15.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("rqlite migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('tag_scope_rqlite_tags') WHERE name = 'EnvironmentID'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM tag_scope_rqlite_schemas WHERE Version = '4.15.0'`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(`DROP TRIGGER tag_scope_rqlite_reject_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration retry failed: %v", err)
	}
	message, err := GetMessage(id)
	if err != nil || !reflect.DeepEqual(message.Tags, []string{"Existing"}) {
		t.Fatal("migration changed the existing message tag")
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("repeated migration failed: %v", err)
	}
}
