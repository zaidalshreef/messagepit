package sendgrid

import (
	"database/sql"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRqliteMailSendTextCharsetAndRestart(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_CHARSET_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = target.String(), config.DBTenantID("sendgrid_charset_rqlite"), false, false, 0
	setup()
	defer storage.Close()
	payload := validPayload(t, map[string]any{"content": []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "Café synthetic"}}})
	if response := makeRequest(t, payload, ""); response.Code != http.StatusAccepted {
		t.Fatalf("rqlite charset capture returned %d", response.Code)
	}
	messages := listMessages(t)
	if len(messages) != 1 {
		t.Fatal("rqlite charset capture was not stored")
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	message, err := storage.ReadMessage(messages[0].ID)
	if err != nil || !strings.Contains(message.Text, "Café synthetic") {
		t.Fatal("rqlite charset capture was corrupted after restart")
	}
	invalid := validPayload(t, map[string]any{"content": []map[string]string{{"type": "text/plain; charset=iso-8859-1", "value": "🙂"}}})
	if response := makeRequest(t, invalid, ""); response.Code != http.StatusBadRequest || storage.CountTotal() != 1 {
		t.Fatal("rqlite accepted unrepresentable text")
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_charset BEFORE INSERT ON sendgrid_charset_rqlite_mailbox_data BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if response := makeRequest(t, payload, ""); response.Code != http.StatusInternalServerError || storage.CountTotal() != 1 {
		t.Fatal("rqlite charset storage failure did not roll back")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_charset`); err != nil {
		t.Fatal(err)
	}
	if response := makeRequest(t, payload, ""); response.Code != http.StatusAccepted || storage.CountTotal() != 2 {
		t.Fatal("rqlite charset capture did not recover")
	}
}
