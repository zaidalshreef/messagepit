package smtpd

import (
	"context"
	"database/sql"
	"fmt"
	"mime"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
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
			headers := "X-PM-Metadata-Scenario: smtpmetadatamarker\r\n" +
				"X-PM-Metadata-Arabic: " + mime.QEncoding.Encode("UTF-8", "مرحبا") + "\r\n" +
				"X-PM-Metadata-Trace: first\r\nX-PM-Metadata-TRACE: second\r\nX-PM-Metadata-Trace1: existing\r\n"
			id, err := send(headers)
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			want := map[string]string{"scenario": "smtpmetadatamarker", "arabic": "مرحبا", "trace": "first", "trace1": "existing", "trace2": "second"}
			if err != nil || !reflect.DeepEqual(message.CaptureMetadata, want) || message.CaptureMetadataUnavailable {
				t.Fatalf("SMTP metadata was not preserved in %s: %+v, %v", mode, message.CaptureMetadata, err)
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
			emptyID, err := send("")
			if err != nil {
				t.Fatal(err)
			}
			empty, err := storage.ReadMessage(emptyID)
			if err != nil || empty.CaptureMetadataUnavailable || len(empty.CaptureMetadata) != 0 {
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
			if err != nil || !reflect.DeepEqual(restored.CaptureMetadata, want) {
				t.Fatal("metadata did not survive database restart")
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
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic SMTP\r\nX-PM-Metadata-Scenario: smtp-rqlite-metadata\r\n\r\nSynthetic body\r\n")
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
				if err != nil || message.CaptureMetadata["scenario"] != "smtp-rqlite-metadata" {
					t.Fatalf("rqlite lost SMTP metadata: %v", err)
				}
				items, _, err := storage.Search("smtp-rqlite-metadata", "UTC", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatal("rqlite SMTP metadata search failed")
				}
			}
			verify()
			storage.ReindexAll()
			verify()
			db, err := sql.Open("rqlite", target.String())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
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
		})
	}
}
