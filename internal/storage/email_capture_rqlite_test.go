package storage

import (
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

// Run only against the disposable loopback rqlite node.
func TestRqliteBlindRecipientCaptureAndRecovery(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_BCC_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.Compression = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldCompression
	})
	for _, compression := range []int{0, 1} {
		t.Run(fmt.Sprintf("compression-%d", compression), func(t *testing.T) {
			config.LocalAuth, config.OpenWorkspace, config.Compression = false, false, compression
			setup("blind_rqlite")
			defer Close()
			capture := EmailCapture{
				Body:            []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody"),
				BlindCopies:     []mail.Address{{Address: "blind-rqlite@example.test", Name: "Synthetic"}},
				CaptureMetadata: map[string]string{"scenario": "rqlite-metadata-qa"},
			}
			id, err := StoreStandaloneEmailCapture(capture, nil)
			if err != nil {
				t.Fatal(err)
			}
			verify := func() {
				t.Helper()
				message, err := ReadMessage(id)
				if err != nil || len(message.Bcc) != 1 || message.Bcc[0].Address != "blind-rqlite@example.test" || message.CaptureMetadata["scenario"] != "rqlite-metadata-qa" {
					t.Fatalf("rqlite lost blind-recipient metadata: %v", err)
				}
				raw, err := GetMessageRaw(id)
				if err != nil || strings.Contains(string(raw), "blind-rqlite@example.test") || strings.Contains(string(raw), "rqlite-metadata-qa") {
					t.Fatalf("rqlite raw message exposed the blind recipient: %v", err)
				}
				items, _, err := Search("bcc:blind-rqlite@example.test", "UTC", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatalf("rqlite blind-recipient search failed: %v", err)
				}
				items, _, err = Search("rqlite-metadata-qa", "UTC", 0, 0, 10)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatalf("rqlite capture metadata search failed: %v", err)
				}
			}
			verify()
			ReindexAll()
			verify()
			trigger := fmt.Sprintf(`CREATE TRIGGER blind_data_failure BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("mailbox_data"))
			if _, err := db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			if _, err := StoreStandaloneEmailCapture(capture, nil); err == nil {
				t.Fatal("rqlite accepted a failed message-body insert")
			}
			if count := CountTotal(); count != 1 {
				t.Fatalf("failed rqlite capture left %d messages, want one", count)
			}
			if _, err := db.Exec(`DROP TRIGGER blind_data_failure`); err != nil {
				t.Fatal(err)
			}
			if _, err := StoreStandaloneEmailCapture(capture, nil); err != nil {
				t.Fatalf("rqlite retry failed: %v", err)
			}
		})
	}
}
