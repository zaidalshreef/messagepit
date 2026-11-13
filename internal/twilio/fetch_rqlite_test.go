package twilio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestRqliteTwilioFetchAndRestart(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_TWILIO_FETCH_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldDelay := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay = oldDB, oldTenant, oldLocal, oldOpen, oldDelay
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay = target.String(), "twilio_fetch_rqlite", false, false, time.Hour
	setup()
	defer storage.Close()
	created := makeRequest(t, "ACsynthetic", url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"synthetic rqlite"}}, "")
	var result twilioMessageResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &result) != nil || !regexp.MustCompile(`^SM[0-9a-f]{32}$`).MatchString(result.SID) {
		t.Fatal("rqlite did not capture a provider-shaped SID")
	}
	check := func() {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic", "MessageSid": result.SID})
		w := httptest.NewRecorder()
		FetchMessage(w, r)
		var message twilioMessageResponse
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &message) != nil || message.Body != "synthetic rqlite" || message.Status != "queued" {
			t.Fatalf("rqlite fetch returned %d or wrong content", w.Code)
		}
		items, total, err := storage.SearchSMS(result.SID, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != result.SID {
			t.Fatalf("rqlite SID search failed: %v", err)
		}
	}
	check()
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	check()
}
