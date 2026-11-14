package twilio

import (
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"modernc.org/sqlite"
)

var deleteGateNumber atomic.Uint64

func TestDeleteCapturedSMSAuthorizationChangesDuringRequest(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("twilio_delete_gate_%d", deleteGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic authorization gate timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	id := f.capture(t, f.env, account, "sender", "recipient", "private-delete-marker")
	token, err := storage.AuthenticateServiceToken(t.Context(), f.writer)
	if err != nil {
		t.Fatal(err)
	}
	database := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer database.Close()
	if _, err := database.Exec(`UPDATE sms_mailbox SET FeedbackConfirmedAt = 0 WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`ALTER TABLE service_tokens RENAME TO service_tokens_backing`); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW service_tokens AS SELECT ID, EnvironmentID, Name, Role, ` + function + `(SecretHash) AS SecretHash, Created, Expires, Revoked FROM service_tokens_backing`
	if _, err := database.Exec(view); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"delete", "redact", "feedback"} {
		for _, tc := range []struct {
			name, change, restore string
			args, restoreArgs     []any
		}{
			{"revoked", `UPDATE service_tokens_backing SET Revoked = 1 WHERE ID = ?`, `UPDATE service_tokens_backing SET Revoked = 0 WHERE ID = ?`, []any{token.ID}, []any{token.ID}},
			{"role changed", `UPDATE service_tokens_backing SET Role = 'viewer' WHERE ID = ?`, `UPDATE service_tokens_backing SET Role = 'developer' WHERE ID = ?`, []any{token.ID}, []any{token.ID}},
			{"ownership moved", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, []any{f.other, id}, []any{f.env, id}},
			{"account changed", `UPDATE sms_mailbox SET AccountSID = 'ACother' WHERE ID = ?`, `UPDATE sms_mailbox SET AccountSID = ? WHERE ID = ?`, []any{id}, []any{account, id}},
		} {
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				armed.Store(true)
				type result struct {
					status int
					body   string
				}
				responses := make(chan result, 1)
				go func() {
					var w *httptest.ResponseRecorder
					if operation == "delete" {
						w = deleteSMSRequest(account, id, f.writer, f.env, "127.0.0.1:1234")
					} else if operation == "redact" {
						w = updateSMSRequest(account, id, f.writer, f.env, "Body=")
					} else {
						w = smsFeedbackRequest(account, id, f.writer, f.env, "Outcome=confirmed")
					}
					responses <- result{w.Code, w.Body.String()}
				}()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("authorization did not pause")
				}
				if _, err := database.Exec(tc.change, tc.args...); err != nil {
					release <- struct{}{}
					t.Fatal(err)
				}
				release <- struct{}{}
				select {
				case response := <-responses:
					if response.status != http.StatusNotFound || strings.Contains(response.body, "private-delete-marker") {
						t.Fatalf("authorization change returned %d or exposed data", response.status)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("delete did not finish")
				}
				if message, err := storage.GetSMS(id); err != nil || message.Body != "private-delete-marker" || message.Feedback != "unconfirmed" {
					t.Fatal("authorization change did not prevent mutation")
				}
				if _, err := database.Exec(tc.restore, tc.restoreArgs...); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
