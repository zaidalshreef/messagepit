package storage

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestDeclaredSMSMediaCorruptionFailsAndRecovers(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	message.MediaURLs = []string{"https://example.test/one", "https://example.test/two"}
	values, _ := url.ParseQuery(job.Events[0].Body)
	values.Set("NumMedia", "2")
	for i, contentType := range []string{"image/jpeg", "audio/mpeg"} {
		values.Set(fmt.Sprintf("MediaUrl%d", i), message.MediaURLs[i])
		values.Set(fmt.Sprintf("MediaContentType%d", i), contentType)
	}
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, types, direction string }{
		{"null", "null", "inbound"},
		{"bad JSON", "synthetic-private-corrupt", "inbound"},
		{"misaligned", `["image/jpeg"]`, "inbound"},
		{"invalid MIME", `["image/*","audio/mpeg"]`, "inbound"},
		{"outgoing declaration", `["image/jpeg","audio/mpeg"]`, "outbound"},
		{"oversized", strings.Repeat("x", 20000), "inbound"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(`UPDATE sms_mailbox SET DeclaredMediaContentTypes = ?, Direction = ? WHERE ID = ?`, tc.types, tc.direction, message.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := GetSMS(message.ID); err == nil || strings.Contains(err.Error(), "synthetic-private-corrupt") {
				t.Fatal("corrupt declarations were exposed or accepted")
			}
		})
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET DeclaredMediaContentTypes = '["image/jpeg","audio/mpeg"]', Direction = 'inbound' WHERE ID = ?`, message.ID); err != nil {
		t.Fatal(err)
	}
	got, err := GetSMS(message.ID)
	if err != nil || !reflect.DeepEqual(got.DeclaredMediaContentTypes, []string{"image/jpeg", "audio/mpeg"}) {
		t.Fatalf("corrected declarations did not recover: %v", err)
	}
}

func TestDeclaredSMSMediaMigrationPreservesLegacyCaptureAndQueue(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	message.MediaURLs = []string{"https://example.test/legacy"}
	values, _ := url.ParseQuery(job.Events[0].Body)
	values.Set("NumMedia", "1")
	values.Set("MediaUrl0", message.MediaURLs[0])
	values.Set("MediaContentType0", "image/png")
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatal(err)
	}
	checkDeclaredSMSMediaMigrationRollback(t, "")
	got, err := GetSMS(message.ID)
	if err != nil || !reflect.DeepEqual(got.MediaURLs, message.MediaURLs) || len(got.DeclaredMediaContentTypes) != 0 {
		t.Fatalf("legacy capture changed during upgrade: %v", err)
	}
	claimed, err := ClaimSMSCallbackJob(ctx, message.ID, time.Now().Add(time.Second))
	if err != nil || claimed == nil || claimed.Events[0].Body != values.Encode() {
		t.Fatalf("legacy pending callback changed during upgrade: %v", err)
	}
}

func checkDeclaredSMSMediaMigrationRollback(t *testing.T, prefix string) {
	t.Helper()
	for _, query := range []string{
		fmt.Sprintf(`ALTER TABLE %ssms_mailbox DROP COLUMN DeclaredMediaContentTypes`, prefix),
		fmt.Sprintf(`DELETE FROM %sschemas WHERE Version = '4.36.0'`, prefix),
		fmt.Sprintf(`CREATE TRIGGER %sreject_media_type_marker BEFORE INSERT ON %sschemas WHEN NEW.Version = '4.36.0' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, prefix, prefix),
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted a rejected version marker")
	}
	var columns, markers int
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM pragma_table_info('%ssms_mailbox') WHERE name = 'DeclaredMediaContentTypes'`, prefix)).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %sschemas WHERE Version = '4.36.0'`, prefix)).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %sreject_media_type_marker`, prefix)); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration failed to recover: %v", err)
	}
}

func TestRqliteDeclaredSMSMediaMigrationAndStandalone(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMS_TYPES_TEST") != "1" {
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
	setup("sms_types_rqlite")
	defer Close()
	links := []string{"https://example.test/legacy"}
	id, err := StoreTwilioSMS(context.Background(), "", nil, "", false, SMSMessage{From: "sender", To: "recipient", Body: "preserve", MediaURLs: links})
	if err != nil {
		t.Fatal(err)
	}
	checkDeclaredSMSMediaMigrationRollback(t, "sms_types_rqlite_")
	got, err := GetSMS(id)
	if err != nil || got.Body != "preserve" || !reflect.DeepEqual(got.MediaURLs, links) || len(got.DeclaredMediaContentTypes) != 0 {
		t.Fatalf("rqlite legacy capture changed: %v", err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatalf("rqlite reconnect failed: %v", err)
	}
	got, err = GetSMS(id)
	if err != nil || !reflect.DeepEqual(got.MediaURLs, links) || len(got.DeclaredMediaContentTypes) != 0 {
		t.Fatalf("rqlite capture did not survive reconnect: %v", err)
	}
}
