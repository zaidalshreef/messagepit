package mailgun

import (
	"database/sql"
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

var sourceAccessGateNumber atomic.Uint64

func TestSourceReadRechecksInFlightChanges(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	name := fmt.Sprintf("source_access_gate_%d", sourceAccessGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(name, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic source read timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	h := newTemplateHarness(t, "local")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "private@example.test"), textField("subject", "Private synthetic"), textField("text", "Private body")}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatalf("capture returned %d", w.Code)
	}
	page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false))
	if len(page.Items) != 1 {
		t.Fatal("expected one source event")
	}
	id := page.Items[0].Storage.Key
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		t.Fatal(err)
	}
	var body []byte
	var compressed int
	if err := db.QueryRow(`SELECT Email, Compressed FROM mailbox_data WHERE ID=?`, id).Scan(&body, &compressed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE mailbox RENAME TO mailbox_backing`); err != nil {
		t.Fatal(err)
	}
	// A synthetic view pauses reads after authentication; production schema is
	// unchanged. The backing table remains available to the second connection.
	if _, err := db.Exec(`CREATE VIEW mailbox AS SELECT ID, MessageID, Size, ` + name + `(Metadata) AS Metadata FROM mailbox_backing`); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"list", "detail"} {
		for _, change := range []string{"revoked", "token-moved", "ownership-moved", "deleted"} {
			t.Run(endpoint+"/"+change, func(t *testing.T) {
				if _, err := db.Exec(`UPDATE service_tokens SET Revoked=0, EnvironmentID=? WHERE ID=?`, h.env, h.token.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`UPDATE message_ownership SET EnvironmentID=? WHERE Kind='email' AND RecordID=?`, h.env, id); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT OR REPLACE INTO mailbox_data (ID, Email, Compressed) VALUES (?, ?, ?)`, id, body, compressed); err != nil {
					t.Fatal(err)
				}
				armed.Store(true)
				responses := make(chan *httptest.ResponseRecorder, 1)
				go func() {
					if endpoint == "list" {
						responses <- sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false)
					} else {
						responses <- sourceRequest(h, "/v3/domains/example.test/messages/"+id, h.writer, h.env, true)
					}
				}()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("source read did not pause")
				}
				var mutationErr error
				switch change {
				case "revoked":
					_, mutationErr = db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, h.token.ID)
				case "token-moved":
					_, mutationErr = db.Exec(`UPDATE service_tokens SET EnvironmentID=? WHERE ID=?`, h.other, h.token.ID)
				case "ownership-moved":
					_, mutationErr = db.Exec(`UPDATE message_ownership SET EnvironmentID=? WHERE Kind='email' AND RecordID=?`, h.other, id)
				case "deleted":
					_, mutationErr = db.Exec(`DELETE FROM mailbox_data WHERE ID=?`, id)
				}
				release <- struct{}{}
				if mutationErr != nil {
					t.Fatal(mutationErr)
				}
				select {
				case w := <-responses:
					want := http.StatusNotFound
					if endpoint == "list" && (change == "ownership-moved" || change == "deleted") {
						want = http.StatusConflict
					}
					if w.Code != want || strings.Contains(w.Body.String(), "private@example.test") || strings.Contains(w.Body.String(), "Private body") {
						t.Fatalf("%s %s returned %d or exposed source data", endpoint, change, w.Code)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("source read did not finish")
				}
			})
		}
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=0, EnvironmentID=? WHERE ID=?`, h.env, h.token.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE message_ownership SET EnvironmentID=? WHERE Kind='email' AND RecordID=?`, h.env, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO mailbox_data (ID, Email, Compressed) VALUES (?, ?, ?)`, id, body, compressed); err != nil {
		t.Fatal(err)
	}
	if page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false)); len(page.Items) != 1 {
		t.Fatal("event read did not recover")
	}
	if w := sourceRequest(h, "/v3/domains/example.test/messages/"+id, h.writer, h.env, true); w.Code != http.StatusOK {
		t.Fatalf("detail did not recover: %d", w.Code)
	}
}
