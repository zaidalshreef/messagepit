package twilio

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func deleteSMSRequest(account, id, credential, environment, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodDelete, "/", nil)
	r.RemoteAddr = remote
	if credential != "" {
		r.SetBasicAuth(account, credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": id})
	w := httptest.NewRecorder()
	DeleteMessage(w, r)
	return w
}

func TestDeleteCapturedSMSRespectsScope(t *testing.T) {
	const account, otherAccount, remote = "ACsynthetic", "ACother", "127.0.0.1:1234"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			id := f.capture(t, f.env, account, "sender", "recipient", "private-delete-marker")
			otherID := f.capture(t, f.env, otherAccount, "sender", "recipient", "other account")
			deleteOne := func(pathAccount, target, credential, environment, address string) *httptest.ResponseRecorder {
				return deleteSMSRequest(pathAccount, target, credential, environment, address)
			}
			if w := deleteOne(otherAccount, id, f.writer, f.env, remote); w.Code != http.StatusNotFound {
				t.Fatalf("wrong account returned %d", w.Code)
			}
			if w := deleteOne(account, "missing-id", f.writer, f.env, remote); w.Code != http.StatusNotFound {
				t.Fatalf("missing ID returned %d", w.Code)
			}
			if mode == "local" {
				if w := deleteOne(account, id, f.viewer, f.env, remote); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer deletion returned %d", w.Code)
				}
				if w := deleteOne(account, id, f.writer, f.env, "192.0.2.1:1234"); w.Code != http.StatusUnauthorized {
					t.Fatalf("remote plaintext deletion returned %d", w.Code)
				}
				_, otherWriter, err := storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if w := deleteOne(account, id, otherWriter, f.env, remote); w.Code != http.StatusNotFound {
					t.Fatalf("foreign environment deletion returned %d", w.Code)
				}
			} else if mode == "open" {
				if w := deleteOne(account, id, "", f.other, remote); w.Code != http.StatusNotFound {
					t.Fatalf("foreign environment deletion returned %d", w.Code)
				}
			} else if w := deleteOne(account, id, "wrong", "", remote); w.Code != http.StatusForbidden {
				t.Fatalf("invalid standalone credential returned %d", w.Code)
			}
			if _, err := storage.GetSMS(id); err != nil {
				t.Fatal("a rejected request deleted the capture")
			}
			w := deleteOne(account, id, f.writer, f.env, remote)
			if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("successful deletion returned %d or unexpected content", w.Code)
			}
			if _, err := storage.GetSMS(id); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("deleted capture remained available")
			}
			if _, err := storage.GetSMS(otherID); err != nil {
				t.Fatal("deletion changed another account's capture")
			}
			if w := deleteOne(account, id, f.writer, f.env, remote); w.Code != http.StatusNotFound {
				t.Fatalf("repeated deletion returned %d", w.Code)
			}
		})
	}
}

func TestDeleteCapturedSMSFailureAndRecovery(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account, remote = "ACsynthetic", "127.0.0.1:1234"
	id := f.capture(t, f.env, account, "sender", "recipient", "private-delete-marker")
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO capture_correlations (Kind, RecordID, CorrelationID, Created) VALUES ('sms', ?, 'synthetic-run', 0)`, []any{id}},
		{`INSERT INTO sms_callback_reports (RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, 'pending', '[]', 0)`, []any{id, f.env}},
		{`INSERT INTO sms_callback_jobs (RecordID, EnvironmentID, TokenID, CallbackURL, Events, Step, Attempt, DelayMS, NextAt) VALUES (?, ?, '', 'http://127.0.0.1/status', '[]', 0, 0, 0, 0)`, []any{id, f.env}},
	} {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	checkRelated := func(expected int) {
		t.Helper()
		for _, table := range []string{"message_ownership", "capture_correlations", "sms_callback_reports", "sms_callback_jobs"} {
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE RecordID = ?`, id).Scan(&count); err != nil || count != expected {
				t.Fatalf("related %s rows = %d, expected %d: %v", table, count, expected, err)
			}
		}
	}
	if _, err := db.Exec(`CREATE TRIGGER synthetic_delete_failure BEFORE DELETE ON sms_mailbox BEGIN SELECT RAISE(ABORT, 'private-failure-marker'); END`); err != nil {
		t.Fatal(err)
	}
	w := deleteSMSRequest(account, id, f.writer, f.env, remote)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-") {
		t.Fatal("storage failure was not reported safely")
	}
	if _, err := storage.GetSMS(id); err != nil {
		t.Fatal("storage failure removed the capture")
	}
	checkRelated(1)
	if _, err := db.Exec(`DROP TRIGGER synthetic_delete_failure`); err != nil {
		t.Fatal(err)
	}
	if w := deleteSMSRequest(account, id, f.writer, f.env, remote); w.Code != http.StatusNoContent {
		t.Fatal("deletion did not recover after the storage failure")
	}
	checkRelated(0)
}

func TestDeleteCapturedSMSRechecksAuthorization(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	id := f.capture(t, f.env, account, "sender", "recipient", "private-delete-marker")
	token, err := storage.AuthenticateServiceToken(context.Background(), f.writer)
	if err != nil {
		t.Fatal(err)
	}
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	for _, tc := range []struct {
		name, change, restore string
		args, restoreArgs     []any
	}{
		{"revoked", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, `UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, []any{token.ID}, []any{token.ID}},
		{"expired", `UPDATE service_tokens SET Expires = ? WHERE ID = ?`, `UPDATE service_tokens SET Expires = ? WHERE ID = ?`, []any{time.Now().Add(-time.Minute).UnixMilli(), token.ID}, []any{token.Expires.UnixMilli(), token.ID}},
		{"role changed", `UPDATE service_tokens SET Role = 'viewer' WHERE ID = ?`, `UPDATE service_tokens SET Role = 'developer' WHERE ID = ?`, []any{token.ID}, []any{token.ID}},
		{"ownership moved", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, []any{f.other, id}, []any{f.env, id}},
		{"account changed", `UPDATE sms_mailbox SET AccountSID = 'ACother' WHERE ID = ?`, `UPDATE sms_mailbox SET AccountSID = 'ACsynthetic' WHERE ID = ?`, []any{id}, []any{id}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(tc.change, tc.args...); err != nil {
				t.Fatal(err)
			}
			if err := storage.DeleteTwilioSMS(context.Background(), token, account, id); !errors.Is(err, storage.ErrRecordNotFound) {
				t.Fatalf("stale authorization allowed deletion: %v", err)
			}
			if _, err := storage.GetSMS(id); err != nil {
				t.Fatal("stale authorization removed the capture")
			}
			if _, err := db.Exec(tc.restore, tc.restoreArgs...); err != nil {
				t.Fatal(err)
			}
		})
	}
	if err := storage.DeleteTwilioSMS(context.Background(), token, account, id); err != nil {
		t.Fatalf("restored authorization did not permit deletion: %v", err)
	}
}
