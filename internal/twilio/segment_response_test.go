package twilio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/gorilla/mux"
)

func TestSMSResponseSegmentEstimates(t *testing.T) {
	const account = "ACsyntheticsegments"
	oldCallback := config.TwilioWebhookURL
	config.TwilioWebhookURL = ""
	t.Cleanup(func() { config.TwilioWebhookURL = oldCallback })

	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			want := map[string]string{}
			for _, tc := range []struct {
				name, body, media, segments string
			}{
				{"single GSM", strings.Repeat("a", 160), "", "1"},
				{"long GSM", strings.Repeat("a", 161), "", "2"},
				{"extended boundary", strings.Repeat("a", 152) + "^" + strings.Repeat("a", 152), "", "3"},
				{"Arabic", strings.Repeat("م", 71), "", "2"},
				{"emoji boundary", strings.Repeat("م", 66) + "😀" + strings.Repeat("م", 66), "", "3"},
				{"media placeholder", strings.Repeat("a", 161), "https://media.example.test/image", "1"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					form := url.Values{"From": {"+15550001111"}, "To": {"+15550002222"}, "Body": {tc.body}}
					if tc.media != "" {
						form.Set("MediaUrl", tc.media)
					}
					path := "/2010-04-01/Accounts/" + account + "/Messages.json"
					request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
					request.RemoteAddr = "127.0.0.1:1234"
					request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					if f.writer != "" {
						request.SetBasicAuth(account, f.writer)
					}
					if f.env != "" {
						request.Header.Set("X-DevLab-Environment", f.env)
					}
					request = mux.SetURLVars(request, map[string]string{"AccountSid": account})
					created := httptest.NewRecorder()
					CreateMessage(created, request)
					var sent twilioMessageResponse
					if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &sent) != nil || sent.NumSegments != tc.segments {
						t.Fatalf("create: status %d, segments %q, want %q", created.Code, sent.NumSegments, tc.segments)
					}
					want[sent.SID] = tc.segments

					request = httptest.NewRequest(http.MethodGet, path, nil)
					request.RemoteAddr = "127.0.0.1:1234"
					if f.viewer != "" {
						request.SetBasicAuth(account, f.viewer)
					}
					if f.env != "" {
						request.Header.Set("X-DevLab-Environment", f.env)
					}
					request = mux.SetURLVars(request, map[string]string{"AccountSid": account, "MessageSid": sent.SID})
					fetched := httptest.NewRecorder()
					FetchMessage(fetched, request)
					var found twilioMessageResponse
					if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &found) != nil || found.NumSegments != tc.segments {
						t.Fatalf("fetch: status %d, segments %q, want %q", fetched.Code, found.NumSegments, tc.segments)
					}
				})
			}
			listed := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &page) != nil || len(page.Messages) != len(want) {
				t.Fatalf("list: status %d, messages %d, want %d", listed.Code, len(page.Messages), len(want))
			}
			for _, message := range page.Messages {
				if segments, ok := want[message.SID]; !ok || message.NumSegments != segments {
					t.Fatalf("list: unexpected message segment estimate %q", message.NumSegments)
				}
			}
		})
	}
}
