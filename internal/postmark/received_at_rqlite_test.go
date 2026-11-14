package postmark

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestRqliteOutboundReceiptTime(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_RECEIPT_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldDates, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.UseMessageDates, config.MaxMessages
	oldKey, oldLogging := config.SendGridAPIKey, logger.NoLogging
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.UseMessageDates, config.MaxMessages = target.String(), config.DBTenantID("receipt_time_rqlite"), false, false, true, 0
	config.SendGridAPIKey, logger.NoLogging = "", true
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.UseMessageDates, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldDates, oldMax
		config.SendGridAPIKey, logger.NoLogging = oldKey, oldLogging
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/email", strings.NewReader(`{"From":"sender@example.test","To":"to@example.test","TextBody":"Synthetic"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.MessageID == "" {
		t.Fatalf("rqlite capture failed: %d", w.Code)
	}
	detail := func() *string {
		t.Helper()
		r := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/detail", nil), map[string]string{"messageid": sent.MessageID})
		w := httptest.NewRecorder()
		GetOutboundMessageDetails(w, r)
		var result struct{ ReceivedAt *string }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("rqlite detail failed: %d", w.Code)
		}
		return result.ReceivedAt
	}
	received := detail()
	if received == nil {
		t.Fatal("rqlite capture timestamp was not stored")
	}
	query := url.Values{"count": {"10"}, "offset": {"0"}, "fromdate": {*received}, "todate": {*received}}
	search := func() int {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/messages/outbound?"+query.Encode(), nil)
		w := httptest.NewRecorder()
		ListOutboundMessages(w, r)
		var result struct{ TotalCount int }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("rqlite search failed: %d", w.Code)
		}
		return result.TotalCount
	}
	if search() != 1 {
		t.Fatal("rqlite search did not match the receipt time")
	}
	db, err := sql.Open("rqlite", target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE receipt_time_rqlite_mailbox SET Metadata = json_remove(Metadata, '$.CapturedAt') WHERE MessageID = ?`, sent.MessageID+"@devlab.invalid"); err != nil {
		t.Fatal(err)
	}
	if detail() != nil || search() != 0 {
		t.Fatal("rqlite legacy capture was treated as having a known time")
	}
}
