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
	"modernc.org/sqlite"
)

func TestListCapturedSMSRechecksAccessAndOwnership(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("twilio_list_gate_%d", fetchGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic list gate timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case release <- struct{}{}:
		default:
		}
	}()
	f := newSMSListFixture(t, "local")
	const account, marker = "ACsynthetic", "private-list-marker"
	id := f.capture(t, f.env, account, "sender", "recipient", marker)
	database := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer database.Close()
	if _, err := database.Exec(`ALTER TABLE sms_mailbox RENAME TO sms_mailbox_backing`); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW sms_mailbox AS SELECT Sort, ID, FromNumber, ToNumber, ` + function + `(Body) AS Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, Direction, OriginalSegments, FeedbackConfirmedAt, ScheduledAt, CanceledAt, ScheduledWork, ScheduledWorkNext, ForcedMMS, QueueState, MediaOrdinals FROM sms_mailbox_backing`
	if _, err := database.Exec(view); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, statement string
		query           string
		args            []any
		corrupt         bool
	}{
		{"revocation", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, "", []any{f.viewerID}, false},
		{"ownership", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, "", []any{f.other, id}, false},
		{"account", `UPDATE sms_mailbox_backing SET AccountSID = 'ACother' WHERE ID = ?`, "", []any{id}, false},
		{"revocation after corrupt data", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, "", []any{f.viewerID}, true},
		{"ownership of filtered capture", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, "?DateSent=2024-01-10", []any{f.other, id}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := database.Exec(`UPDATE service_tokens SET Revoked = 0, Expires = ? WHERE ID = ?`, time.Now().Add(time.Hour).UnixMilli(), f.viewerID); err != nil {
				t.Fatal(err)
			}
			if _, err := database.Exec(`UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, f.env, id); err != nil {
				t.Fatal(err)
			}
			media := "[]"
			if tc.corrupt {
				media = "private-corrupt-marker"
			}
			if _, err := database.Exec(`UPDATE sms_mailbox_backing SET AccountSID = ?, MediaURLs = ? WHERE ID = ?`, account, media, id); err != nil {
				t.Fatal(err)
			}
			armed.Store(true)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				result <- f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json"+tc.query, f.viewer, f.env)
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("the synthetic list read did not pause")
			}
			if _, err := database.Exec(tc.statement, tc.args...); err != nil {
				release <- struct{}{}
				t.Fatal(err)
			}
			release <- struct{}{}
			select {
			case response := <-result:
				if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), marker) || strings.Contains(response.Body.String(), "private-corrupt-marker") {
					t.Fatalf("%s during list returned %d or exposed content", tc.name, response.Code)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("list did not finish after the read resumed")
			}
		})
	}
}
