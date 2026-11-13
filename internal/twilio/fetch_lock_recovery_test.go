package twilio

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"modernc.org/sqlite"
)

var startupGateNumber atomic.Uint64

// The first startup may initialize DeletedSize on a background connection.
// Hold that real writer while the fetch fixture updates a synthetic SMS.
func TestFetchFixtureWaitsForStartupMigration(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldWAL := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL
	oldDelay, oldWebhook, oldToken := config.TwilioCallbackDelay, config.TwilioWebhookURL, config.TwilioAuthToken
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = oldDB, oldTenant, oldLocal, oldOpen, oldWAL
		config.TwilioCallbackDelay, config.TwilioWebhookURL, config.TwilioAuthToken = oldDelay, oldWebhook, oldToken
	})
	config.Database = filepath.Join(t.TempDir(), "fetch-startup.db")
	config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = "", false, false, false
	config.TwilioCallbackDelay, config.TwilioWebhookURL, config.TwilioAuthToken = time.Hour, "", ""

	entered, release := make(chan struct{}, 1), make(chan struct{})
	function := fmt.Sprintf("fetch_startup_writer_%d", startupGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return int64(0), nil
		case <-time.After(8 * time.Second):
			return nil, fmt.Errorf("synthetic startup writer timed out")
		}
	}); err != nil {
		t.Fatal(err)
	}
	var id string
	var original storage.SMSMessage
	func() {
		if err := storage.InitDB(); err != nil {
			t.Fatal(err)
		}
		defer storage.Close()
		created := makeRequest(t, "ACsynthetic", url.Values{
			"To": {"+15552223333"}, "Body": {"synthetic lock fixture"},
			"MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"},
		}, "")
		var sent twilioMessageResponse
		if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &sent) != nil {
			t.Fatal("synthetic Messaging Service capture failed")
		}
		id = sent.SID
		var err error
		original, err = storage.GetSMS(id)
		if err != nil {
			t.Fatal(err)
		}
	}()
	preparation, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	reset, err := preparation.Exec(`UPDATE settings SET Value = NULL WHERE Key = 'DeletedSize'`)
	if err != nil {
		preparation.Close()
		t.Fatal(err)
	}
	if count, err := reset.RowsAffected(); err != nil || count != 1 {
		preparation.Close()
		t.Fatalf("could not restore the fresh-database setting: %v", err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER pause_fetch_startup BEFORE INSERT ON settings WHEN NEW.Key = 'DeletedSize' BEGIN SELECT %s(); END`, function)
	if _, err := preparation.Exec(trigger); err != nil {
		preparation.Close()
		t.Fatal(err)
	}
	if err := preparation.Close(); err != nil {
		t.Fatal(err)
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("startup migration did not enter the synthetic writer gate")
	}

	short := openFetchFixtureDB(t, config.Database, 75*time.Millisecond)
	defer short.Close()
	_, err = short.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, time.Now().Add(-3*time.Hour).UnixMilli(), id)
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code() != 5 {
		t.Fatalf("a sustained lock did not return SQLITE_BUSY: %v", err)
	}
	var storedTime int64
	if err := short.QueryRow(`SELECT Created FROM sms_mailbox WHERE ID = ?`, id).Scan(&storedTime); err != nil || storedTime != original.Created.UnixMilli() {
		t.Fatalf("a rejected update changed the message: %v", err)
	}
	fixture := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer func() {
		releaseOnce.Do(func() { close(release) })
		_ = fixture.Close()
	}()
	updated := time.Now().Add(-3 * time.Hour).UnixMilli()
	started, result := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		_, err := fixture.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, updated, id)
		result <- err
	}()
	<-started
	select {
	case err := <-result:
		t.Fatalf("fixture update returned while the startup writer held the lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("fixture update did not recover after the writer committed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fixture update did not finish after the writer was released")
	}
	if message, err := storage.GetSMS(id); err != nil || message.Created.UnixMilli() != updated {
		t.Fatalf("fixture update did not persist after recovery: %v", err)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic", "MessageSid": id})
	w := httptest.NewRecorder()
	FetchMessage(w, r)
	var message twilioMessageResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &message) != nil || message.Status != "delivered" {
		t.Fatalf("fetch after the contended update returned %d with status %q", w.Code, message.Status)
	}
}
