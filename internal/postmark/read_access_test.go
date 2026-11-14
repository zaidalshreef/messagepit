package postmark

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"modernc.org/sqlite"
)

var emailReadGateNumber atomic.Uint64

func TestCapturedEmailReadRechecksAccess(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("email_read_gate_%d", emailReadGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic read timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	f := newValidationFixture(t, "local")
	created := f.request("/email", `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"synthetic-private-marker"}`, f.writer)
	var sent result
	if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &sent) != nil {
		t.Fatal("fixture capture failed")
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatal("fixture capture missing")
	}
	reader, secret, err := storage.IssueServiceToken(context.Background(), f.env, "read test", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`ALTER TABLE mailbox_data RENAME TO mailbox_data_backing`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE VIEW mailbox_data AS SELECT ID, ` + function + `(Email) AS Email, Compressed FROM mailbox_data_backing`); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"details", "dump", "list"} {
		for _, tc := range []struct {
			name, query string
			args        []any
		}{
			{"revoked", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, []any{reader.ID}},
			{"moved", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'email' AND RecordID = ?`, []any{f.other, items[0].ID}},
		} {
			t.Run(endpoint+"/"+tc.name, func(t *testing.T) {
				if _, err := f.db.Exec(`UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, reader.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'email' AND RecordID = ?`, f.env, items[0].ID); err != nil {
					t.Fatal(err)
				}
				armed.Store(true)
				responses := make(chan *httptest.ResponseRecorder, 1)
				go func() {
					r := httptest.NewRequest(http.MethodGet, "/", nil)
					r.RemoteAddr = "127.0.0.1:1234"
					r.Header.Set(tokenHeader, secret)
					r = mux.SetURLVars(r, map[string]string{"messageid": sent.MessageID})
					w := httptest.NewRecorder()
					if endpoint == "details" {
						GetOutboundMessageDetails(w, r)
					} else if endpoint == "dump" {
						GetOutboundMessageDump(w, r)
					} else {
						ListOutboundMessages(w, r)
					}
					responses <- w
				}()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("read did not pause")
				}
				if _, err := f.db.Exec(tc.query, tc.args...); err != nil {
					release <- struct{}{}
					t.Fatal(err)
				}
				release <- struct{}{}
				select {
				case w := <-responses:
					if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-private-marker") {
						t.Fatalf("read after %s returned %d or exposed the body", tc.name, w.Code)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("read did not finish")
				}
			})
		}
	}
}
