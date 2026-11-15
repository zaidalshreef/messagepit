package smtpd

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPApplicationMetadata(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging = filepath.Join(t.TempDir(), "smtp-metadata.db"), "", mode == "local", mode == "open", 0, true
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging
			})
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var envs []string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic SMTP metadata")
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"First", "Second"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					environments, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(environments) != 1 {
						t.Fatal("missing environment")
					}
					envs = append(envs, environments[0].ID)
				}
			}
			var token storage.ServiceToken
			if mode == "local" {
				_, secret, err := storage.IssueServiceToken(ctx, envs[0], "synthetic SMTP", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				token, err = serviceauth.Authenticate(ctx, secret)
				if err != nil {
					t.Fatal(err)
				}
			}
			send := func(headers string) (string, error) {
				message := "From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic SMTP metadata\r\n" + headers + "\r\nSynthetic body\r\n"
				environment := ""
				var credential *storage.ServiceToken
				if mode != "standalone" {
					environment = envs[0]
				}
				if mode == "local" {
					credential = &token
				}
				return saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, []byte(message), nil, environment, credential)
			}
			headers := "X-PM-Tag: release-v1\r\n" +
				"X-PM-Metadata-Scenario: smtpmetadatamarker\r\n" +
				"X-Mailgun-Variables: {\"campaign\":\"smtpcampaignmarker\",\r\n \"number\":123}\r\n" +
				"X-Mailgun-Variables: {\"enabled\":true}\r\n" +
				"X-PM-Metadata-Arabic: " + mime.QEncoding.Encode("UTF-8", "مرحبا") + "\r\n" +
				"X-PM-Metadata-Trace: first\r\nX-PM-Metadata-TRACE: second\r\nX-PM-Metadata-Trace1: existing\r\n"
			id, err := send(headers)
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			want := map[string]string{"scenario": "smtpmetadatamarker", "campaign": "smtpcampaignmarker", "number": "123", "enabled": "true", "arabic": "مرحبا", "trace": "first", "trace1": "existing", "trace2": "second"}
			if err != nil || !reflect.DeepEqual(message.CaptureMetadata, want) || message.CaptureMetadataUnavailable {
				t.Fatalf("SMTP metadata was not preserved in %s: %+v, %v", mode, message.CaptureMetadata, err)
			}
			if !slices.Contains(message.Tags, "release-v1") {
				t.Fatalf("SMTP application tag was not captured in %s", mode)
			}
			if message.CaptureTagsUnavailable {
				t.Fatal("valid SMTP tag was marked unavailable")
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !strings.Contains(string(raw), "X-PM-Metadata-Scenario: smtpmetadatamarker") {
				t.Fatal("original SMTP header was not retained")
			}
			if mode == "standalone" {
				items, _, err := storage.Search("smtpmetadatamarker", "", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("standalone metadata search failed")
				}
			} else {
				items, _, err := storage.SearchEnvironmentMessages(envs[0], "smtpmetadatamarker", "", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("scoped metadata search failed")
				}
				other, _, err := storage.SearchEnvironmentMessages(envs[1], "smtpmetadatamarker", "", 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("metadata search crossed environments")
				}
			}
			if mode == "standalone" {
				items, _, err := storage.Search("smtpcampaignmarker", "", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("standalone header metadata was not searchable")
				}
			} else {
				items, _, err := storage.SearchEnvironmentMessages(envs[0], "smtpcampaignmarker", "", 0, 0, 10)
				other, _, otherErr := storage.SearchEnvironmentMessages(envs[1], "smtpcampaignmarker", "", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id || otherErr != nil || len(other) != 0 {
					t.Fatal("header metadata search crossed environments or lost its message")
				}
			}
			literalTag := `مرحبا "qa" / [tag]`
			encodedTag := mime.BEncoding.Encode("UTF-8", literalTag)
			literalID, err := send("x-pm-tag: " + encodedTag + "\r\n")
			if err != nil {
				t.Fatal(err)
			}
			literalMessage, err := storage.ReadMessage(literalID)
			if err != nil || !slices.Contains(literalMessage.Tags, literalTag) || literalMessage.CaptureTagsUnavailable {
				t.Fatal("encoded SMTP tag was not preserved literally")
			}
			encodedQuery, _ := json.Marshal(literalTag)
			query := "tag-exact:" + string(encodedQuery)
			if mode == "standalone" {
				items, _, err := storage.Search(query, "", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != literalID {
					t.Fatal("standalone literal SMTP tag filter failed")
				}
			} else {
				items, _, err := storage.SearchEnvironmentMessages(envs[0], query, "", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != literalID {
					t.Fatal("scoped literal SMTP tag filter failed")
				}
				other, _, err := storage.SearchEnvironmentMessages(envs[1], query, "", 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("SMTP tag filter crossed environments")
				}
			}
			longTag := strings.Repeat("ش", 1000)
			longID, err := send("X-PM-Tag: " + mime.BEncoding.Encode("UTF-8", longTag) + "\r\n")
			if err != nil {
				t.Fatal(err)
			}
			longMessage, err := storage.ReadMessage(longID)
			if err != nil || !slices.Contains(longMessage.Tags, longTag) || longMessage.CaptureTagsUnavailable {
				t.Fatal("SMTP tag at the documented limit was not captured")
			}
			blankID, err := send("X-PM-Tag:\r\n")
			if err != nil {
				t.Fatal(err)
			}
			blank, err := storage.ReadMessage(blankID)
			if err != nil || blank.CaptureTagsUnavailable || len(blank.Tags) != 0 {
				t.Fatal("empty SMTP tag was not treated as absent")
			}
			var invalidTagID string
			for _, bad := range []string{
				"X-PM-Tag: first\r\nX-PM-Tag: second\r\n",
				"X-PM-Tag: " + strings.Repeat("x", 1001) + "\r\n",
				"X-PM-Tag: " + strings.Repeat("x", 32<<10+1) + "\r\n",
				"X-PM-Tag: " + string([]byte{0xff}) + "\r\n",
				"X-PM-Tag: =?unknown-charset?Q?value?=\r\n",
				"X-PM-Tag: =?UTF-8?B?YQo=?=\r\n",
			} {
				invalidTagID, err = send(bad)
				if err != nil {
					t.Fatalf("invalid tag rejected an otherwise valid email: %v", err)
				}
				got, err := storage.ReadMessage(invalidTagID)
				if err != nil || !got.CaptureTagsUnavailable || len(got.Tags) != 0 {
					t.Fatal("invalid SMTP tag was represented as complete")
				}
				raw, err := storage.GetMessageRaw(invalidTagID)
				if err != nil || !strings.Contains(string(raw), "X-PM-Tag:") {
					t.Fatal("unavailable SMTP tag was not retained in the raw message")
				}
			}
			emptyID, err := send("")
			if err != nil {
				t.Fatal(err)
			}
			empty, err := storage.ReadMessage(emptyID)
			if err != nil || empty.CaptureMetadataUnavailable || empty.CaptureTagsUnavailable || len(empty.CaptureMetadata) != 0 {
				t.Fatal("a message without application metadata was marked unavailable")
			}
			var boundary strings.Builder
			for i := 0; i < 9; i++ {
				fmt.Fprintf(&boundary, "X-PM-Metadata-field%d: value\r\n", i)
			}
			fmt.Fprintf(&boundary, "X-PM-Metadata-%s: %s\r\n", strings.Repeat("n", 20), mime.BEncoding.Encode("UTF-8", strings.Repeat("ر", 80)))
			boundaryID, err := send(boundary.String())
			if err != nil {
				t.Fatalf("metadata at documented limits was rejected: %v", err)
			}
			atLimit, err := storage.ReadMessage(boundaryID)
			if err != nil || atLimit.CaptureMetadataUnavailable || len(atLimit.CaptureMetadata) != 10 || atLimit.CaptureMetadata[strings.Repeat("n", 20)] != strings.Repeat("ر", 80) {
				t.Fatal("metadata at documented limits was not preserved")
			}
			var tooMany strings.Builder
			for i := 0; i < 11; i++ {
				fmt.Fprintf(&tooMany, "X-PM-Metadata-field%d: value\r\n", i)
			}
			for _, bad := range []string{
				"X-PM-Metadata-: value\r\n",
				"X-PM-Metadata-" + strings.Repeat("n", 21) + ": value\r\n",
				"X-PM-Metadata-name: " + strings.Repeat("x", 81) + "\r\n",
				"X-PM-Metadata-name: " + string([]byte{0xff}) + "\r\n",
				"X-PM-Metadata-name: =?unknown-charset?Q?value?=\r\n",
				"X-PM-Metadata-name: =?UTF-8?B?YQo=?=\r\n",
				"X-PM-Metadata-" + strings.Repeat("n", 20) + ": one\r\nX-PM-Metadata-" + strings.Repeat("n", 20) + ": two\r\n",
				tooMany.String(),
			} {
				id, err := send("X-PM-Metadata-valid: should-not-be-indexed\r\n" + bad)
				if err != nil {
					t.Fatalf("invalid metadata rejected an otherwise valid email: %v", err)
				}
				got, err := storage.ReadMessage(id)
				if err != nil || !got.CaptureMetadataUnavailable || len(got.CaptureMetadata) != 0 {
					t.Fatal("invalid metadata was only partly exposed")
				}
				raw, err := storage.GetMessageRaw(id)
				if err != nil || !strings.Contains(string(raw), "X-PM-Metadata-valid: should-not-be-indexed") {
					t.Fatal("invalid metadata did not remain in the original message")
				}
			}
			if mode == "standalone" {
				items, _, err := storage.Search("should-not-be-indexed", "", 0, 0, 10)
				if err != nil || len(items) != 0 {
					t.Fatal("unavailable metadata was indexed in standalone mode")
				}
			} else {
				items, _, err := storage.SearchEnvironmentMessages(envs[0], "should-not-be-indexed", "", 0, 0, 10)
				if err != nil || len(items) != 0 {
					t.Fatal("unavailable metadata was indexed in a project environment")
				}
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			count := func() int {
				t.Helper()
				var n int
				if err := db.QueryRow(`SELECT count(*) FROM mailbox`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			before := count()
			counts := func() []int {
				t.Helper()
				var result []int
				for _, table := range []string{"mailbox", "mailbox_data", "tags", "message_tags", "message_ownership"} {
					var n int
					if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
						t.Fatal(err)
					}
					result = append(result, n)
				}
				return result
			}
			beforeTagFailure := counts()
			categoryHeaders := "X-PM-Tag: category-primary\r\nX-SMTPAPI: {\"category\":[\"category-primary\",\"category-secondary\"]}\r\n"
			if _, err := db.Exec(`CREATE TRIGGER fail_second_smtp_category BEFORE INSERT ON message_tags WHEN EXISTS (SELECT 1 FROM message_tags WHERE ID = NEW.ID) BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := send(categoryHeaders); err == nil || !reflect.DeepEqual(counts(), beforeTagFailure) {
				t.Fatal("failed second SMTP category left partial capture data")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_second_smtp_category`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_smtp_category AFTER INSERT ON message_tags BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if _, err := send(categoryHeaders); err == nil || !reflect.DeepEqual(counts(), beforeTagFailure) {
					t.Fatal("in-flight credential revocation left category capture data")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_smtp_category`); err != nil {
					t.Fatal(err)
				}
			}
			categoryID, err := send(categoryHeaders)
			if err != nil {
				t.Fatalf("SMTP category capture did not recover: %v", err)
			}
			beforeTagFailure = counts()
			if _, err := db.Exec(`CREATE TRIGGER fail_smtp_tag BEFORE INSERT ON message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := send("X-PM-Tag: smtp-new-atomic-tag\r\n"); err == nil || !reflect.DeepEqual(counts(), beforeTagFailure) {
				t.Fatal("failed SMTP tag insertion left partial capture data")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_smtp_tag`); err != nil {
				t.Fatal(err)
			}
			if _, err := send("X-PM-Tag: smtp-new-atomic-tag\r\n"); err != nil {
				t.Fatalf("SMTP tag insertion did not recover: %v", err)
			}
			before = count()
			if _, err := db.Exec(`CREATE TRIGGER fail_smtp_metadata BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := send(headers); err == nil {
				t.Fatal("injected storage failure was accepted")
			}
			if count() != before {
				t.Fatal("failed capture left a partial message")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_smtp_metadata`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_smtp_metadata AFTER INSERT ON mailbox BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if _, err := send(headers); err == nil {
					t.Fatal("in-transaction token revocation was ignored")
				}
				if count() != before {
					t.Fatal("revoked capture left a partial message")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_smtp_metadata`); err != nil {
					t.Fatal(err)
				}
			}
			retryID, err := send(headers)
			if err != nil {
				t.Fatalf("retry after storage failure failed: %v", err)
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			restored, err := storage.ReadMessage(retryID)
			if err != nil || !reflect.DeepEqual(restored.CaptureMetadata, want) || !slices.Contains(restored.Tags, "release-v1") {
				t.Fatal("metadata or application tag did not survive database restart")
			}
			restoredCategory, err := storage.ReadMessage(categoryID)
			if err != nil || restoredCategory.CaptureTagsUnavailable || !slices.Contains(restoredCategory.Tags, "category-primary") || !slices.Contains(restoredCategory.Tags, "category-secondary") {
				t.Fatal("SMTP categories did not survive database restart")
			}
			invalidAfterRestart, err := storage.ReadMessage(invalidTagID)
			if err != nil || !invalidAfterRestart.CaptureTagsUnavailable {
				t.Fatal("unavailable tag status did not survive database restart")
			}
		})
	}
}

// Run only with the network-isolated rqlite fixture.
func TestRqliteSMTPApplicationMetadata(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SMTP_METADATA_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression, oldLogging := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression, oldLogging
	})
	for _, compression := range []int{0, 1} {
		t.Run(fmt.Sprintf("compression-%d", compression), func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression, logger.NoLogging = target.String(), config.DBTenantID("smtp_metadata_rqlite"), false, false, 0, compression, true
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			if err := storage.DeleteAllMessages(); err != nil {
				t.Fatal(err)
			}
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic SMTP\r\nX-PM-Tag: smtp-rqlite-tag\r\nX-SMTPAPI: {\"category\":[\"smtp-rqlite-tag\",\"smtp-rqlite-category\"],\"unique_args\":{\"event\":\"rqliteeventmarker\"}}\r\nX-PM-Metadata-Scenario: smtp-rqlite-metadata\r\nX-Mailgun-Variables: {\"header\":\"smtp-rqlite-header\"}\r\nX-SES-MESSAGE-TAGS: campaign=rqlitesmtptag\r\n\r\nSynthetic body\r\n")
			send := func() (string, error) {
				return saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, body, nil, "", nil)
			}
			id, err := send()
			if err != nil {
				t.Fatal(err)
			}
			verify := func() {
				t.Helper()
				message, err := storage.ReadMessage(id)
				if err != nil || message.CaptureMetadata["scenario"] != "smtp-rqlite-metadata" || message.CaptureMetadata["header"] != "smtp-rqlite-header" || message.CaptureMetadata["event"] != "rqliteeventmarker" || message.CaptureMetadata["campaign"] != "rqlitesmtptag" || !slices.Contains(message.Tags, "smtp-rqlite-tag") || !slices.Contains(message.Tags, "smtp-rqlite-category") {
					t.Fatalf("rqlite lost SMTP metadata or tags: %v", err)
				}
				items, _, err := storage.Search("smtp-rqlite-metadata", "UTC", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("rqlite SMTP metadata search failed")
				}
				items, _, err = storage.Search("rqliteeventmarker", "UTC", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("rqlite SMTP event argument search failed")
				}
				items, _, err = storage.Search("rqlitesmtptag", "UTC", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("rqlite SMTP message-tag search failed")
				}
			}
			verify()
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			verify()
			storage.ReindexAll()
			verify()
			db, err := sql.Open("rqlite", target.String())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			tagTrigger := fmt.Sprintf(`CREATE TRIGGER smtp_tag_failure BEFORE INSERT ON %smessage_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, config.TenantID)
			if _, err := db.Exec(tagTrigger); err != nil {
				t.Fatal(err)
			}
			if _, err := send(); err == nil || storage.CountTotal() != 1 {
				t.Fatal("rqlite tag failure left a partial SMTP capture")
			}
			if _, err := db.Exec(`DROP TRIGGER smtp_tag_failure`); err != nil {
				t.Fatal(err)
			}
			trigger := fmt.Sprintf(`CREATE TRIGGER smtp_metadata_failure BEFORE INSERT ON %smailbox_data BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, config.TenantID)
			if _, err := db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			if _, err := send(); err == nil || storage.CountTotal() != 1 {
				t.Fatal("rqlite failure left a partial SMTP capture")
			}
			if _, err := db.Exec(`DROP TRIGGER smtp_metadata_failure`); err != nil {
				t.Fatal(err)
			}
			if _, err := send(); err != nil {
				t.Fatalf("rqlite SMTP retry failed: %v", err)
			}
			bad := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic SMTP\r\nX-PM-Tag: first\r\nX-PM-Tag: second\r\n\r\nBody\r\n")
			badID, err := saveToDatabase(&net.TCPAddr{}, "sender@example.test", []string{"recipient@example.test"}, bad, nil, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			badMessage, err := storage.ReadMessage(badID)
			if err != nil || !badMessage.CaptureTagsUnavailable || len(badMessage.Tags) != 0 {
				t.Fatal("rqlite lost unavailable SMTP tag status")
			}
		})
	}
}
