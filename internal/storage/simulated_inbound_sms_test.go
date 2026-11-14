package storage

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/websession"
)

func simulatedInboundFixture(t *testing.T) (context.Context, SMSMessage, SMSCallbackJob) {
	t.Helper()
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "inbound-sms.db"))
	oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
	config.OpenWorkspace, config.LocalAuth = true, false
	t.Cleanup(func() { config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal })
	setup("")
	t.Cleanup(Close)
	id, err := NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	message := SMSMessage{ID: id, From: "+15550001111", To: "+15550002222", Body: "Synthetic reply", AccountSID: "ACsynthetic"}
	values := url.Values{"MessageSid": {id}, "SmsSid": {id}, "SmsMessageSid": {id}, "SmsStatus": {"received"}, "AccountSid": {message.AccountSID}, "From": {message.From}, "To": {message.To}, "Body": {message.Body}, "NumMedia": {"0"}, "NumSegments": {"1"}}
	job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/incoming", Events: []SMSCallbackEvent{{Status: "received", Body: values.Encode(), Origin: SMSCallbackOriginOpen}}}
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	return actor, message, job
}

func TestSimulatedInboundSMSCommitsWithCallbackAndRecoversFromFailure(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	if _, err := db.Exec(`CREATE TRIGGER reject_inbound_job BEFORE INSERT ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err == nil {
		t.Fatal("inbound capture succeeded when its callback could not be stored")
	}
	for _, table := range []string{"sms_mailbox", "message_ownership", "sms_callback_reports", "sms_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed inbound capture left a partial %s record", table)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER reject_inbound_job`); err != nil {
		t.Fatal(err)
	}
	captures, stop, err := scopedevents.SubscribeCaptures(LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("inbound capture did not recover: %v", err)
	}
	stored, err := GetSMS(message.ID)
	if err != nil || stored.Direction != "inbound" || stored.Body != message.Body {
		t.Fatalf("stored incoming capture is incorrect: %v", err)
	}
	select {
	case <-captures:
		t.Fatal("a user-authored simulation generated an OTP capture notification")
	default:
	}
	claimed, err := ClaimSMSCallbackJob(ctx, message.ID, time.Now().Add(time.Second))
	if err != nil || claimed == nil || claimed.Events[0].Status != "received" {
		t.Fatalf("incoming callback was not queued: %v", err)
	}
	if err := MarkSMSCallbackRunning(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	attempt := SMSCallbackAttempt{Status: "received", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}
	if finished, err := RecordSMSCallbackAttempt(ctx, claimed, attempt, false, time.Now()); err != nil || !finished {
		t.Fatalf("incoming callback did not complete: %v", err)
	}
	if err := DeleteEnvironmentRecord(ctx, "sms", message.ID, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	var reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_reports`).Scan(&reports); err != nil || reports != 0 {
		t.Fatal("deleting the simulated message left its report")
	}
}

func TestSimulatedInboundSMSRejectsMismatchedContentAndRevokedWriter(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	values, err := url.ParseQuery(job.Events[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	values.Set("Body", "a different message")
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("mismatched message was accepted: %v", err)
	}
	values.Set("Body", message.Body)
	job.Events[0].Body = values.Encode()
	token, _, err := IssueServiceToken(ctx, LegacyEnvironmentID, "synthetic writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	job.TokenID = token.ID
	job.Events[0].Origin = SMSCallbackOriginService
	if err := RevokeServiceToken(ctx, LegacyEnvironmentID, token.ID); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(service, LegacyEnvironmentID, message, job); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked writer could queue an incoming message: %v", err)
	}
	stats, err := GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("rejected incoming request left a capture")
	}
}

func TestSimulatedInboundSMSRejectsControlCharactersAndExtraFields(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	values, err := url.ParseQuery(job.Events[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	message.Body = "synthetic\x00message"
	values.Set("Body", message.Body)
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("incoming message accepted a control character: %v", err)
	}
	message.Body = "synthetic message"
	values.Set("Body", message.Body)
	values.Set("Unapproved", "field")
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("incoming event accepted an unexpected field: %v", err)
	}
}

func TestSimulatedInboundSMSBoundsUnicodeMessageLength(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	values, err := url.ParseQuery(job.Events[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	message.Body = strings.Repeat("😀", 1601)
	values.Set("Body", message.Body)
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("overlong incoming message was accepted: %v", err)
	}
	message.Body = strings.Repeat("😀", 1600)
	values.Set("Body", message.Body)
	values.Set("NumSegments", "49")
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("maximum-length Unicode message was rejected: %v", err)
	}
}

func TestSimulatedInboundSMSDoesNotQueueIfDirectionWriteIsSkipped(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	if _, err := db.Exec(`CREATE TRIGGER skip_inbound_direction BEFORE UPDATE OF Direction ON sms_mailbox BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err == nil {
		t.Fatal("incoming callback was queued without recording its direction")
	}
	for _, table := range []string{"sms_mailbox", "message_ownership", "sms_callback_reports", "sms_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed direction write left a partial %s record", table)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER skip_inbound_direction`); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("incoming simulation did not recover after direction write failure: %v", err)
	}
}

func TestSimulatedInboundSMSDoesNotQueueIfReportWriteIsSkipped(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	if _, err := db.Exec(`CREATE TRIGGER skip_inbound_report BEFORE INSERT ON sms_callback_reports BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err == nil {
		t.Fatal("incoming callback was queued without its activity report")
	}
	for _, table := range []string{"sms_mailbox", "message_ownership", "sms_callback_reports", "sms_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed report write left a partial %s record", table)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER skip_inbound_report`); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("incoming simulation did not recover after report write failure: %v", err)
	}
}

func TestSimulatedInboundSMSMediaValidationAndStorage(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	message.Body = ""
	message.MediaURLs = []string{"https://media.example.test/a?signature=synthetic", "http://media.example.test/b"}
	values, err := url.ParseQuery(job.Events[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	values.Set("Body", "")
	values.Set("NumMedia", "2")
	values.Set("MediaUrl0", message.MediaURLs[0])
	values.Set("MediaContentType0", "image/jpeg")
	values.Set("MediaUrl1", message.MediaURLs[1])
	values.Set("MediaContentType1", "audio/mpeg")
	job.Events[0].Body = values.Encode()
	if _, err := db.Exec(`CREATE TRIGGER reject_media_job BEFORE INSERT ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err == nil {
		t.Fatal("media capture succeeded when queue insertion failed")
	}
	for _, table := range []string{"sms_mailbox", "message_ownership", "sms_callback_reports", "sms_callback_jobs"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed media capture left a partial %s record", table)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER reject_media_job`); err != nil {
		t.Fatal(err)
	}
	captures, stop, err := scopedevents.SubscribeCaptures(LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("valid incoming media did not recover: %v", err)
	}
	select {
	case <-captures:
		t.Fatal("incoming media simulation generated an OTP alert")
	default:
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatalf("storage reconnect failed: %v", err)
	}
	claimed, err := ClaimSMSCallbackJob(ctx, message.ID, time.Now().Add(time.Second))
	if err != nil || claimed == nil || len(claimed.Events) != 1 || claimed.Events[0].Body != values.Encode() {
		t.Fatalf("incoming media callback did not survive reconnect: %v", err)
	}
	stored, err := GetSMS(message.ID)
	if err != nil || stored.Direction != "inbound" || !reflect.DeepEqual(stored.MediaURLs, message.MediaURLs) {
		t.Fatalf("incoming media was not preserved: %v", err)
	}
}

func TestSimulatedInboundSMSMediaRejectsInconsistentCallback(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	message.MediaURLs = []string{"https://media.example.test/first"}
	values, _ := url.ParseQuery(job.Events[0].Body)
	values.Set("NumMedia", "1")
	values.Set("MediaUrl0", message.MediaURLs[0])
	values.Set("MediaContentType0", "image/png")
	cases := []struct {
		name string
		edit func(url.Values)
	}{
		{"missing type", func(v url.Values) { v.Del("MediaContentType0") }},
		{"invalid type", func(v url.Values) { v.Set("MediaContentType0", "image/*") }},
		{"type parameters", func(v url.Values) { v.Set("MediaContentType0", "image/png; charset=utf-8") }},
		{"bad URL", func(v url.Values) { v.Set("MediaUrl0", "file:///secret") }},
		{"different URL", func(v url.Values) { v.Set("MediaUrl0", "https://media.example.test/other") }},
		{"duplicate field", func(v url.Values) { v.Add("MediaUrl0", v.Get("MediaUrl0")) }},
		{"noncanonical index", func(v url.Values) { v.Set("MediaUrl00", v.Get("MediaUrl0")); v.Del("MediaUrl0") }},
		{"extra field", func(v url.Values) { v.Set("MediaUrl1", "https://media.example.test/extra") }},
		{"noncanonical count", func(v url.Values) { v.Set("NumMedia", "01") }},
		{"too many", func(v url.Values) { v.Set("NumMedia", "11") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copy := url.Values{}
			for key, list := range values {
				copy[key] = append([]string(nil), list...)
			}
			tc.edit(copy)
			job.Events[0].Body = copy.Encode()
			if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
				t.Fatalf("invalid media callback accepted: %v", err)
			}
		})
	}
	if stats, err := GetSMSMailboxStats(); err != nil || stats.Total != 0 {
		t.Fatal("rejected callbacks left a message")
	}
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("valid callback did not recover: %v", err)
	}
}

func TestSimulatedInboundSMSMediaExactFormBudget(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	values, _ := url.ParseQuery(job.Events[0].Body)
	values.Set("NumMedia", "10")
	for i := 0; i < 10; i++ {
		index := strconv.Itoa(i)
		mediaURL := "https://example.test/" + index
		message.MediaURLs = append(message.MediaURLs, mediaURL)
		values.Set("MediaUrl"+index, mediaURL)
		values.Set("MediaContentType"+index, "image/png")
	}
	remaining := MaxIncomingSMSCallbackBytes - len(values.Encode())
	for i := 0; i < len(message.MediaURLs) && remaining > 0; i++ {
		available := MaxSMSMediaURLBytes - len(message.MediaURLs[i])
		if available > remaining {
			available = remaining
		}
		message.MediaURLs[i] += strings.Repeat("x", available)
		values.Set("MediaUrl"+strconv.Itoa(i), message.MediaURLs[i])
		remaining -= available
	}
	if remaining != 0 || len(values.Encode()) != MaxIncomingSMSCallbackBytes {
		t.Fatal("failed to create exact callback boundary")
	}
	last := len(message.MediaURLs) - 1
	message.MediaURLs[last] += "x"
	values.Set("MediaUrl"+strconv.Itoa(last), message.MediaURLs[last])
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); !errors.Is(err, ErrInvalidSMSCallbackJob) {
		t.Fatalf("over-budget callback was accepted: %v", err)
	}
	message.MediaURLs[last] = strings.TrimSuffix(message.MediaURLs[last], "x")
	values.Set("MediaUrl"+strconv.Itoa(last), message.MediaURLs[last])
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatalf("exact budget and ten references rejected: %v", err)
	}
}

func TestSimulatedInboundMediaDeclarationsSurviveCallbackAndRestart(t *testing.T) {
	ctx, message, job := simulatedInboundFixture(t)
	message.MediaURLs = []string{"https://example.test/one", "https://example.test/two"}
	values, _ := url.ParseQuery(job.Events[0].Body)
	values.Set("NumMedia", "2")
	values.Set("MediaUrl0", message.MediaURLs[0])
	values.Set("MediaContentType0", "image/jpeg")
	values.Set("MediaUrl1", message.MediaURLs[1])
	values.Set("MediaContentType1", "audio/mpeg")
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, message, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := ClaimSMSCallbackJob(ctx, message.ID, time.Now().Add(time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("callback not claimed: %v", err)
	}
	if err := MarkSMSCallbackRunning(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if finished, err := RecordSMSCallbackAttempt(ctx, claimed, SMSCallbackAttempt{Status: "received", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}, false, time.Now()); err != nil || !finished {
		t.Fatalf("callback not completed: %v", err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	stored, err := GetSMS(message.ID)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var detail struct{ DeclaredMediaContentTypes []string }
	if err := json.Unmarshal(encoded, &detail); err != nil || !reflect.DeepEqual(detail.DeclaredMediaContentTypes, []string{"image/jpeg", "audio/mpeg"}) {
		t.Fatalf("declared media types were lost after callback completion and restart: %v", err)
	}
}
