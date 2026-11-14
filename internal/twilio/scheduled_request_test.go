package twilio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestScheduledSMSRequestBoundaries(t *testing.T) {
	const service = "MG0123456789abcdef0123456789abcdef"
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	stamp := func(offset time.Duration) string { return now.Add(offset).Format(time.RFC3339) }
	for _, test := range []struct {
		name    string
		form    url.Values
		service string
		valid   bool
	}{
		{"omitted", nil, "", true},
		{"minimum", url.Values{"ScheduleType": {"fixed"}, "SendAt": {stamp(15 * time.Minute)}}, service, true},
		{"maximum", url.Values{"ScheduleType": {"fixed"}, "SendAt": {stamp(35 * 24 * time.Hour)}}, service, true},
		{"too soon", url.Values{"ScheduleType": {"fixed"}, "SendAt": {stamp(15*time.Minute - time.Second)}}, service, false},
		{"too late", url.Values{"ScheduleType": {"fixed"}, "SendAt": {stamp(35*24*time.Hour + time.Second)}}, service, false},
		{"missing time", url.Values{"ScheduleType": {"fixed"}}, service, false},
		{"missing type", url.Values{"SendAt": {stamp(time.Hour)}}, service, false},
		{"no service", url.Values{"ScheduleType": {"fixed"}, "SendAt": {stamp(time.Hour)}}, "", false},
		{"wrong type", url.Values{"ScheduleType": {"FIXED"}, "SendAt": {stamp(time.Hour)}}, service, false},
		{"bad time", url.Values{"ScheduleType": {"fixed"}, "SendAt": {"private-invalid-marker"}}, service, false},
		{"empty", url.Values{"ScheduleType": {""}, "SendAt": {""}}, service, false},
		{"duplicate", url.Values{"ScheduleType": {"fixed", "fixed"}, "SendAt": {stamp(time.Hour)}}, service, false},
		{"wrong field case", url.Values{"scheduleType": {"fixed"}, "SendAt": {stamp(time.Hour)}}, service, false},
		{"ambiguous field case", url.Values{"ScheduleType": {"fixed"}, "sendAt": {stamp(time.Hour)}, "SendAt": {stamp(time.Hour)}}, service, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := requestedSMSSchedule(test.form, test.service, now)
			if (err == nil) != test.valid {
				t.Fatalf("valid = %t: %v", test.valid, err)
			}
			if err != nil && strings.Contains(err.Error(), "private-invalid-marker") {
				t.Fatal("validation exposed supplied data")
			}
		})
	}
}

func TestScheduledSMSCreateAndCancelContract(t *testing.T) {
	const account, service = "ACsynthetic", "MG0123456789abcdef0123456789abcdef"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			var captures <-chan scopedevents.Capture
			if mode != "standalone" {
				var stop func()
				var err error
				captures, stop, err = scopedevents.SubscribeCaptures(f.env)
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
			}
			due := time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)
			extra := url.Values{"From": {""}, "MessagingServiceSid": {service}, "ScheduleType": {"fixed"}, "SendAt": {due}}
			created := createSMSBodyForLimitTest(f, "Synthetic code 123456", f.writer, extra)
			var message twilioMessageResponse
			if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &message) != nil || message.SID == "" || message.Status != "scheduled" || message.From != nil || message.DateSent != nil || message.NumSegments != "0" || created.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("scheduled create returned %d or wrong state", created.Code)
			}
			if captures != nil {
				select {
				case <-captures:
					t.Fatal("scheduled request emitted a capture before its due time")
				default:
				}
			}
			fetched := fetchSMSBodyForLimitTest(f, message.SID, f.viewer)
			var fetchedMessage twilioMessageResponse
			if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &fetchedMessage) != nil || fetchedMessage.Status != "scheduled" || fetchedMessage.DateSent != nil {
				t.Fatal("scheduled message was not fetchable in its pending state")
			}
			listed := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json?PageSize=10", f.viewer, f.env)
			var page struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].Status != "scheduled" {
				t.Fatal("scheduled message was not listed in its pending state")
			}
			if w := updateSMSRequest("ACother", message.SID, f.writer, f.env, "Status=canceled"); w.Code != http.StatusNotFound {
				t.Fatal("another account canceled a scheduled SMS")
			}
			if mode == "local" {
				if w := updateSMSRequest(account, message.SID, f.viewer, f.env, "Status=canceled"); w.Code != http.StatusUnauthorized {
					t.Fatal("viewer canceled a scheduled SMS")
				}
				_, foreign, err := storage.IssueServiceToken(context.Background(), f.other, "foreign writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if w := updateSMSRequest(account, message.SID, foreign, f.env, "Status=canceled"); w.Code != http.StatusNotFound {
					t.Fatal("another environment canceled a scheduled SMS")
				}
			} else if mode == "open" {
				if w := updateSMSRequest(account, message.SID, "", f.other, "Status=canceled"); w.Code != http.StatusNotFound {
					t.Fatal("another environment canceled a scheduled SMS")
				}
			}
			for _, form := range []string{"Status=queued", "Status=canceled&Status=canceled", "Status=canceled&Body=", "status=canceled"} {
				if w := updateSMSRequest(account, message.SID, f.writer, f.env, form); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid cancellation returned %d", w.Code)
				}
			}
			canceled := updateSMSRequest(account, message.SID, f.writer, f.env, "Status=canceled")
			var result twilioMessageResponse
			if canceled.Code != http.StatusOK || json.Unmarshal(canceled.Body.Bytes(), &result) != nil || result.Status != "canceled" || result.DateSent != nil {
				t.Fatal("cancellation did not return the canceled resource")
			}
			again := updateSMSRequest(account, message.SID, f.writer, f.env, "Status=canceled")
			var failure struct{ Code int }
			if again.Code != http.StatusBadRequest || json.Unmarshal(again.Body.Bytes(), &failure) != nil || failure.Code != 30409 {
				t.Fatal("repeated cancellation did not return 30409")
			}
			if captures != nil {
				select {
				case <-captures:
					t.Fatal("cancellation emitted a capture event")
				default:
				}
			}
		})
	}
}

func TestScheduledSMSRejectsQueryFormDuplicate(t *testing.T) {
	f := newSMSListFixture(t, "local")
	body := url.Values{"From": {"sender"}, "To": {"recipient"}, "Body": {"synthetic"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}}
	r := httptest.NewRequest(http.MethodPost, "/?ScheduleType=fixed", strings.NewReader(body.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "127.0.0.1:1234"
	r.SetBasicAuth("ACsynthetic", f.writer)
	r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatal("duplicate schedule field across query and form was accepted")
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("duplicate schedule request created a capture")
	}
}

func TestScheduledSMSRejectsCancellationAfterDue(t *testing.T) {
	f := newSMSListFixture(t, "local")
	extra := url.Values{"MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}}
	created := createSMSBodyForLimitTest(f, "synthetic", f.writer, extra)
	var message twilioMessageResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &message) != nil {
		t.Fatal("unable to create scheduled message")
	}
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	past := time.Now().Add(-time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ?, ScheduledWorkNext = ? WHERE ID = ?`, past, past, message.SID); err != nil {
		t.Fatal(err)
	}
	w := updateSMSRequest("ACsynthetic", message.SID, f.writer, f.env, "Status=canceled")
	var result struct{ Code int }
	if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Code != 30409 {
		t.Fatal("scheduled message canceled after its due time")
	}
}

func TestScheduledSMSRejectsTimeAfterCredentialExpiry(t *testing.T) {
	f := newSMSListFixture(t, "local")
	_, shortLived, err := storage.IssueServiceToken(context.Background(), f.env, "short-lived writer", access.Developer, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	extra := url.Values{"MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "ScheduleType": {"fixed"}, "SendAt": {time.Now().Add(20 * time.Minute).UTC().Format(time.RFC3339)}}
	rejected := createSMSBodyForLimitTest(f, "synthetic", shortLived, extra)
	if rejected.Code != http.StatusBadRequest || !strings.Contains(rejected.Body.String(), "service token expiration") {
		t.Fatalf("schedule beyond credential expiry returned %d", rejected.Code)
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("rejected schedule left a capture")
	}
	accepted := createSMSBodyForLimitTest(f, "synthetic", f.writer, extra)
	if accepted.Code != http.StatusCreated {
		t.Fatalf("schedule before credential expiry returned %d", accepted.Code)
	}
}
