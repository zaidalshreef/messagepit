package twilio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestRqliteTwilioListAndReconnect(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_TWILIO_LIST_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldToken := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken = oldDB, oldTenant, oldLocal, oldOpen, oldToken
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioAuthToken = target.String(), "twilio_list_rqlite", false, false, ""
	setup()
	defer storage.Close()
	for range 3 {
		w := makeRequest(t, "ACsynthetic", url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"synthetic rqlite"}}, "")
		if w.Code != http.StatusCreated {
			t.Fatalf("capture returned %d", w.Code)
		}
		assertUnknownSMSPrice(t, "rqlite create", w)
	}
	check := func() {
		t.Helper()
		path := "/2010-04-01/Accounts/ACsynthetic/Messages.json?PageSize=2"
		seen := map[string]bool{}
		for path != "" {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
			w := httptest.NewRecorder()
			ListMessages(w, r)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
				Next     *string                 `json:"next_page_uri"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil {
				t.Fatalf("rqlite list returned %d", w.Code)
			}
			for _, message := range page.Messages {
				if message.Body != "synthetic rqlite" || seen[message.SID] {
					t.Fatal("rqlite list changed or repeated a capture")
				}
				if message.Price != nil || message.PriceUnit != nil {
					t.Fatal("rqlite list invented an amount or currency")
				}
				seen[message.SID] = true
			}
			path = ""
			if page.Next != nil {
				path = *page.Next
			}
		}
		if len(seen) != 3 {
			t.Fatalf("rqlite list returned %d captures", len(seen))
		}
	}
	check()
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	check()
	created := makeRequest(t, "ACsynthetic", url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"synthetic media"}, "MediaUrl": {"https://example.test/private?token=synthetic"}}, "")
	var message twilioMessageResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &message) != nil || message.SID == "" {
		t.Fatal("rqlite media capture failed")
	}
	var mediaSID string
	checkMedia := func() {
		t.Helper()
		w := mediaRequest(smsListFixture{}, "ACsynthetic", message.SID, "", "", "", "", "list")
		var page struct {
			Items []simulatedMedia `json:"media_list"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].SourceURL != "https://example.test/private?token=synthetic" {
			t.Fatalf("rqlite media list returned %d or incorrect metadata", w.Code)
		}
		if mediaSID == "" {
			mediaSID = page.Items[0].SID
		} else if mediaSID != page.Items[0].SID {
			t.Fatal("rqlite media ID changed after reconnect")
		}
		detail := mediaRequest(smsListFixture{}, "ACsynthetic", message.SID, page.Items[0].SID, "", "", "", "detail")
		if detail.Code != http.StatusOK {
			t.Fatalf("rqlite media detail returned %d", detail.Code)
		}
	}
	checkMedia()
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	checkMedia()
	if w := deleteSMSRequest("ACsynthetic", message.SID, "", "", "127.0.0.1:1234"); w.Code != http.StatusNoContent {
		t.Fatal("rqlite media parent cleanup failed")
	}
	if w := mediaRequest(smsListFixture{}, "ACsynthetic", message.SID, "", "", "", "", "list"); w.Code != http.StatusNotFound {
		t.Fatal("rqlite deletion retained media metadata")
	}
}
