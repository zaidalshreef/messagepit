package twilio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMSMediaQueryReferencesAreCapturedOrRejected(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldPolicy, oldWebhook, oldDelay := config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay
			t.Cleanup(func() {
				config.ScopedCallbackPolicyFile, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldPolicy, oldWebhook, oldDelay
			})
			f := newSMSListFixture(t, mode)
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", 0
			var fetched atomic.Int32
			callbacks := make(chan string, 3)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/media" {
					fetched.Add(1)
				} else {
					_ = r.ParseForm()
					callbacks <- r.FormValue("MessageStatus")
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			callback := receiver.URL + "/status"
			if mode != "standalone" {
				setScopedPolicy(t, f.env, callback)
			}
			base := func(body string) url.Values {
				return url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {body}}
			}
			first := receiver.URL + "/media?item=body"
			second := receiver.URL + "/media?item=query&token=synthetic"
			form := base("Synthetic")
			form.Add("MediaUrl", first)
			response := requestScalarSMS(f, form, url.Values{"MediaUrl": {second}}, f.writer)
			var created twilioMessageResponse
			if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.NumMedia != "2" || !strings.HasPrefix(created.SID, "MM") {
				t.Fatalf("combined media returned %d or lost a reference", response.Code)
			}
			capture, err := storage.GetSMS(created.SID)
			if err != nil || !reflect.DeepEqual(capture.MediaURLs, []string{first, second}) {
				t.Fatal("combined media did not preserve body-then-query order")
			}
			mediaOnly := requestScalarSMS(f, base(""), url.Values{"MediaUrl": {second}}, f.writer)
			if mediaOnly.Code != http.StatusCreated || json.Unmarshal(mediaOnly.Body.Bytes(), &created) != nil || created.NumMedia != "1" {
				t.Fatalf("query-only media returned %d", mediaOnly.Code)
			}
			for name, tc := range map[string]struct{ form, query url.Values }{
				"invalid query URL":               {base("Synthetic"), url.Values{"MediaUrl": {"javascript:private-value"}}},
				"query case variant":              {base("Synthetic"), url.Values{"mediaurl": {"private-value"}}},
				"body case variant":               {url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic"}, "mediaURL": {"private-value"}}, nil},
				"combined count limit":            {url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic"}, "MediaUrl": {first, first, first, first, first, first}}, url.Values{"MediaUrl": {second, second, second, second, second}}},
				"smart encoding with query media": {url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"Synthetic"}, "SmartEncoded": {"true"}}, url.Values{"MediaUrl": {second}}},
			} {
				tc.form.Set("StatusCallback", callback)
				got := requestScalarSMS(f, tc.form, tc.query, f.writer)
				if got.Code != http.StatusBadRequest || strings.Contains(got.Body.String(), "private-value") {
					t.Errorf("%s returned %d or exposed the input", name, got.Code)
				}
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 2 {
				t.Fatal("rejected media requests created a capture")
			}
			select {
			case <-callbacks:
				t.Fatal("rejected media request sent a callback")
			case <-time.After(100 * time.Millisecond):
			}
			valid := base("Recovery")
			valid.Set("StatusCallback", callback)
			if got := requestScalarSMS(f, valid, url.Values{"MediaUrl": {second}}, f.writer); got.Code != http.StatusCreated {
				t.Fatalf("valid media retry returned %d", got.Code)
			}
			for _, want := range []string{"queued", "sent", "delivered"} {
				select {
				case got := <-callbacks:
					if got != want {
						t.Fatalf("callback %q, want %q", got, want)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("missing %s callback", want)
				}
			}
			if mode != "standalone" {
				waitForScopedCallbacks(t)
				other, err := storage.ListEnvironmentSMS(f.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("media capture crossed environments")
				}
			}
			if fetched.Load() != 0 {
				t.Fatal("media reference was fetched")
			}
		})
	}
}
