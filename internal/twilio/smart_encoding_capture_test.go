package twilio

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSmartEncodedCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			original := "“" + strings.Repeat("a", 100) + "”—½"
			want := `"` + strings.Repeat("a", 100) + `"-1/2`
			response := createSMSBodyForLimitTest(f, original, f.writer, url.Values{"SmartEncoded": {"true"}})
			var created twilioMessageResponse
			if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil {
				t.Fatalf("smart-encoded capture returned HTTP %d", response.Code)
			}
			if created.Body != want || created.NumSegments != "1" || response.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("capture did not expose the transformed message and segment estimate: %+v", created)
			}
			captured, err := storage.GetSMS(created.SID)
			if err != nil || captured.Body != want {
				t.Fatalf("transformed body was not stored: %v", err)
			}
			fetched := fetchSMSBodyForLimitTest(f, created.SID, f.viewer)
			var result twilioMessageResponse
			if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &result) != nil || result.Body != want || result.NumSegments != "1" {
				t.Fatalf("fetch did not retain the transformed body and estimate: %d", fetched.Code)
			}
			if mode == "local" && fetchSMSBodyForLimitTest(f, created.SID, f.foreign).Code != http.StatusNotFound {
				t.Fatal("another environment read the transformed capture")
			}
			redacted := updateSMSRequest("ACsynthetic", created.SID, f.writer, f.env, "Body=")
			if redacted.Code != http.StatusOK || json.Unmarshal(redacted.Body.Bytes(), &result) != nil || result.Body != "" || result.NumSegments != "1" {
				t.Fatal("body clearing did not retain the transformed segment estimate")
			}
			source := "“A”—½ ＡＢ １２ مرحبا🙂"
			wantMixed := `"A"-1/2 AB 12 مرحبا🙂`
			scheduled := createSMSBodyForLimitTest(f, source, f.writer, url.Values{
				"SmartEncoded": {"TRUE"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"},
				"ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)},
			})
			if scheduled.Code != http.StatusCreated || json.Unmarshal(scheduled.Body.Bytes(), &result) != nil || result.Body != wantMixed || result.Status != "scheduled" || result.NumSegments != "0" {
				t.Fatalf("scheduled smart-encoded capture returned %d or wrong content", scheduled.Code)
			}
			storedScheduled, err := storage.GetSMS(result.SID)
			if err != nil || storedScheduled.Body != wantMixed {
				t.Fatal("scheduled capture did not preserve transformed content")
			}
		})
	}
}

func TestSmartEncodingLimitsAndStorageRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			option := url.Values{"SmartEncoded": {"true"}}
			for _, body := range []string{"\u200b", strings.Repeat("½", 534), string([]byte{0xff})} {
				response := createSMSBodyForLimitTest(f, body, f.writer, option)
				if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), body) {
					t.Fatalf("empty, expanded or invalid body returned %d", response.Code)
				}
			}
			database := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer database.Close()
			if _, err := database.Exec(`CREATE TRIGGER reject_smart_encoding BEFORE INSERT ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'synthetic-private-failure'); END`); err != nil {
				t.Fatal(err)
			}
			failed := createSMSBodyForLimitTest(f, "Synthetic “code”", f.writer, option)
			if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), "synthetic-private-failure") {
				t.Fatalf("storage failure returned %d or exposed internal details", failed.Code)
			}
			stats, err := storage.GetSMSMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("invalid or failed request left a capture")
			}
			if _, err := database.Exec(`DROP TRIGGER reject_smart_encoding`); err != nil {
				t.Fatal(err)
			}
			retry := createSMSBodyForLimitTest(f, "Synthetic “code”", f.writer, option)
			var captured twilioMessageResponse
			if retry.Code != http.StatusCreated || json.Unmarshal(retry.Body.Bytes(), &captured) != nil || captured.Body != `Synthetic "code"` {
				t.Fatalf("smart encoding did not recover after storage failure: %d", retry.Code)
			}
		})
	}
}
