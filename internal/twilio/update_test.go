package twilio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func updateSMSRequest(account, id, credential, environment, form string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if credential != "" {
		r.SetBasicAuth(account, credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": id})
	w := httptest.NewRecorder()
	UpdateMessage(w, r)
	return w
}

func TestRedactIncomingSMSCallbackFailureAndRecovery(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account, private = "ACsynthetic", "private-incoming-body"
	id := f.capture(t, f.env, account, "sender", "recipient", private)
	database := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer database.Close()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`UPDATE sms_mailbox SET Direction = 'inbound' WHERE ID = ?`, []any{id}},
		{`INSERT INTO sms_callback_reports (RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, 'pending', '[]', 0)`, []any{id, f.env}},
		{`INSERT INTO sms_callback_jobs (RecordID, EnvironmentID, TokenID, CallbackURL, Events, Step, Attempt, DelayMS, NextAt) VALUES (?, ?, '', 'http://127.0.0.1/status', ?, 0, 0, 0, 0)`, []any{id, f.env, private}},
		{`CREATE TRIGGER synthetic_redact_failure BEFORE DELETE ON sms_callback_jobs BEGIN SELECT RAISE(ABORT, 'private-failure-marker'); END`, nil},
	} {
		if _, err := database.Exec(statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	w := updateSMSRequest(account, id, f.writer, f.env, "Body=")
	message, err := storage.GetSMS(id)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-") || err != nil || message.Body != private {
		t.Fatal("failed callback cleanup did not roll back redaction safely")
	}
	if _, err := database.Exec(`DROP TRIGGER synthetic_redact_failure`); err != nil {
		t.Fatal(err)
	}
	if w := updateSMSRequest(account, id, f.writer, f.env, "Body="); w.Code != http.StatusOK {
		t.Fatalf("redaction did not recover: %d", w.Code)
	}
	var jobs int
	var report string
	if err := database.QueryRow(`SELECT COUNT(*) FROM sms_callback_jobs WHERE RecordID = ?`, id).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("pending incoming callback retained the body")
	}
	if err := database.QueryRow(`SELECT State FROM sms_callback_reports WHERE RecordID = ?`, id).Scan(&report); err != nil || report != "stopped" {
		t.Fatal("callback report did not reflect stopped delivery")
	}
}

func TestRedactCapturedSMS(t *testing.T) {
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			body := strings.Repeat("a", 161)
			id := f.capture(t, f.env, account, "sender", "recipient", body)
			for _, invalid := range []string{"", "Body=not-empty", "Body=&Body=", "Body=&unknown=1"} {
				w := updateSMSRequest(account, id, f.writer, f.env, invalid)
				var failure struct{ Code int }
				if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != 30400 {
					t.Fatalf("invalid update %q returned %d", invalid, w.Code)
				}
			}
			notScheduled := updateSMSRequest(account, id, f.writer, f.env, "Status=canceled")
			var cancellationError struct{ Code int }
			if notScheduled.Code != http.StatusBadRequest || json.Unmarshal(notScheduled.Body.Bytes(), &cancellationError) != nil || cancellationError.Code != 30409 {
				t.Fatal("non-scheduled message did not return the cancellation error")
			}
			r := httptest.NewRequest(http.MethodPost, "/?Body=not-empty", strings.NewReader("Body="))
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if f.writer != "" {
				r.SetBasicAuth(account, f.writer)
			}
			if f.env != "" {
				r.Header.Set("X-DevLab-Environment", f.env)
			}
			r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": id})
			ambiguous := httptest.NewRecorder()
			UpdateMessage(ambiguous, r)
			if ambiguous.Code != http.StatusBadRequest {
				t.Fatal("ambiguous query and form parameters were accepted")
			}
			if w := updateSMSRequest("ACother", id, f.writer, f.env, "Body="); w.Code != http.StatusNotFound {
				t.Fatalf("wrong account returned %d", w.Code)
			}
			if mode == "open" {
				if w := updateSMSRequest(account, id, "", f.other, "Body="); w.Code != http.StatusNotFound {
					t.Fatalf("other environment returned %d", w.Code)
				}
			} else if mode == "local" {
				if w := updateSMSRequest(account, id, f.viewer, f.env, "Body="); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
			} else if w := updateSMSRequest(account, id, "wrong", "", "Body="); w.Code != http.StatusForbidden {
				t.Fatalf("invalid credential returned %d", w.Code)
			}
			w := updateSMSRequest(account, id, f.writer, f.env, url.Values{"Body": {""}}.Encode())
			var response twilioMessageResponse
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.SID != id || response.Body != "" || response.NumSegments != "2" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("redaction returned %d or changed message details", w.Code)
			}
			message, err := storage.GetSMS(id)
			if err != nil || message.Body != "" || message.To != "recipient" || message.From != "sender" {
				t.Fatal("redaction did not retain the captured record")
			}
			if w := updateSMSRequest(account, id, f.writer, f.env, "Body="); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.NumSegments != "2" {
				t.Fatal("repeated redaction changed the original segment estimate")
			}
			if w := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json", f.viewer, f.env); w.Code != http.StatusOK || strings.Contains(w.Body.String(), body) || !strings.Contains(w.Body.String(), `"num_segments":"2"`) {
				t.Fatal("message list retained the redacted body or changed its segments")
			}
		})
	}
}
