package twilio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestExplicitMMSRequestBoundary(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMSListFixture(t, mode)
			body := strings.Repeat("a", 161)
			for _, form := range []url.Values{
				{"SendAsMms": {"true"}},
				{"SendAsMms": {"TRUE"}, "MediaUrl": {"https://example.test/synthetic"}},
				{"SendAsMms": {""}},
				{"SendAsMms": {"invalid"}},
				{"SendAsMms": {"false", "true"}},
				{"sendAsMms": {"false"}},
			} {
				response := createSMSBodyForLimitTest(fixture, body, fixture.writer, form)
				if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), body) {
					t.Errorf("unsupported or ambiguous MMS request returned %d", response.Code)
				}
			}
			form := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {body}, "SendAsMms": {"false"}}
			request := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json?SendAsMms=false", strings.NewReader(form.Encode()))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.RemoteAddr = "127.0.0.1:1234"
			if fixture.writer != "" {
				request.SetBasicAuth("ACsynthetic", fixture.writer)
			}
			if fixture.env != "" {
				request.Header.Set("X-DevLab-Environment", fixture.env)
			}
			request = mux.SetURLVars(request, map[string]string{"AccountSid": "ACsynthetic"})
			duplicate := httptest.NewRecorder()
			CreateMessage(duplicate, request)
			if duplicate.Code != http.StatusBadRequest {
				t.Fatal("query/form duplicate was accepted")
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("rejected MMS requests created captures")
			}
			for _, form := range []url.Values{nil, {"SendAsMms": {"false"}}} {
				response := createSMSBodyForLimitTest(fixture, body, fixture.writer, form)
				var message twilioMessageResponse
				if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.Body != body || message.NumSegments != "2" || !strings.HasPrefix(message.SID, "SM") {
					t.Fatalf("ordinary SMS did not recover: %d", response.Code)
				}
			}
			media := createSMSBodyForLimitTest(fixture, body, fixture.writer, url.Values{"SendAsMms": {"false"}, "MediaUrl": {"https://example.test/synthetic"}})
			var mediaMessage twilioMessageResponse
			if media.Code != http.StatusCreated || json.Unmarshal(media.Body.Bytes(), &mediaMessage) != nil || mediaMessage.NumMedia != "1" || mediaMessage.NumSegments != "1" || !strings.HasPrefix(mediaMessage.SID, "MM") {
				t.Fatal("ordinary media capture changed when forced MMS was disabled")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentSMS(fixture.other, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("SMS captures crossed environments")
				}
			}
			if mode == "local" && createSMSBodyForLimitTest(fixture, body, fixture.viewer, url.Values{"SendAsMms": {"true"}}).Code != http.StatusUnauthorized {
				t.Fatal("viewer bypassed write authorization")
			}
		})
	}
}
