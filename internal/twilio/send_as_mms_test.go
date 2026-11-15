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

func TestForcedMMSCreateFetchAndList(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			body := strings.Repeat("a", 161)
			response := createSMSBodyForLimitTest(f, body, f.writer, url.Values{"SendAsMms": {"true"}})
			var created twilioMessageResponse
			if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.Body != body || created.NumSegments != "1" || created.NumMedia != "0" || !strings.HasPrefix(created.SID, "MM") || response.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("forced MMS create returned %d or an invalid simulation", response.Code)
			}
			message, err := storage.GetSMS(created.SID)
			if err != nil || !message.ForcedMMS {
				t.Fatal("forced MMS mode was not saved on the capture")
			}
			var fetched twilioMessageResponse
			fetch := fetchSMSBodyForLimitTest(f, created.SID, f.viewer)
			if fetch.Code != http.StatusOK || json.Unmarshal(fetch.Body.Bytes(), &fetched) != nil || fetched.NumSegments != "1" || fetched.NumMedia != "0" {
				t.Fatalf("forced MMS fetch returned %d or changed the estimate", fetch.Code)
			}
			listed := f.request("ACsynthetic", "/2010-04-01/Accounts/ACsynthetic/Messages.json", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].NumSegments != "1" {
				t.Fatal("forced MMS list did not retain the estimate")
			}
			var summaries []storage.SMSMessageSummary
			if mode == "standalone" {
				summaries, err = storage.ListSMS(0, 10)
			} else {
				summaries, err = storage.ListEnvironmentSMS(f.env, 0, 10)
			}
			if err != nil || len(summaries) != 1 || !summaries[0].ForcedMMS {
				t.Fatal("inbox list did not identify requested MMS")
			}
			redacted := updateSMSRequest("ACsynthetic", created.SID, f.writer, f.env, "Body=")
			var afterRedaction twilioMessageResponse
			if redacted.Code != http.StatusOK || json.Unmarshal(redacted.Body.Bytes(), &afterRedaction) != nil || afterRedaction.Body != "" || afterRedaction.NumSegments != "1" {
				t.Fatal("redaction lost the forced MMS estimate")
			}
			message, err = storage.GetSMS(created.SID)
			if err != nil || !message.ForcedMMS {
				t.Fatal("redaction lost the requested MMS mode")
			}
			media := createSMSBodyForLimitTest(f, body, f.writer, url.Values{"SendAsMms": {"TRUE"}, "MediaUrl": {"https://example.test/synthetic"}})
			var createdMedia twilioMessageResponse
			if media.Code != http.StatusCreated || json.Unmarshal(media.Body.Bytes(), &createdMedia) != nil || createdMedia.NumMedia != "1" || createdMedia.NumSegments != "1" || !strings.HasPrefix(createdMedia.SID, "MM") {
				t.Fatal("forced MMS with media was not captured")
			}
			if rejected := createSMSBodyForLimitTest(f, body, f.writer, url.Values{"SendAsMms": {"true"}, "SmartEncoded": {"true"}}); rejected.Code != http.StatusBadRequest {
				t.Fatal("unsupported smart encoding with forced MMS was accepted")
			}
			if mode == "local" && fetchSMSBodyForLimitTest(f, created.SID, f.foreign).Code != http.StatusNotFound {
				t.Fatal("another environment fetched the forced MMS")
			}
		})
	}
}
