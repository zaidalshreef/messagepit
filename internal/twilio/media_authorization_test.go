package twilio

import (
	"context"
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

func TestMediaReadRechecksInFlightChanges(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("twilio_media_gate_%d", fetchGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic media gate timed out")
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
	oldWAL := config.DisableWAL
	config.DisableWAL = false
	t.Cleanup(func() { config.DisableWAL = oldWAL })
	f := newSMSListFixture(t, "local")
	const account, secret = "ACsynthetic", "synthetic-private-query"
	id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{
		AccountSID: account, From: "sender", To: "recipient", Body: "synthetic", MediaURLs: []string{"https://example.test/file?token=" + secret},
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := simulatedMediaSID(id, 0)
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	if _, err := db.Exec(`UPDATE sms_mailbox SET Direction = 'inbound', DeclaredMediaContentTypes = '["application/x-private-declaration"]' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE sms_mailbox RENAME TO sms_mailbox_backing`); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW sms_mailbox AS SELECT Sort, ID, FromNumber, ToNumber, Body, AccountSID, Read, Created, ` + function + `(MediaURLs) AS MediaURLs, MessagingServiceSID, Direction, OriginalSegments, FeedbackConfirmedAt, ScheduledAt, CanceledAt, ScheduledWork, ScheduledWorkNext, DeclaredMediaContentTypes, ForcedMMS, QueueState, MediaOrdinals FROM sms_mailbox_backing`
	if _, err := db.Exec(view); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE media_test_backup AS SELECT * FROM sms_mailbox_backing WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	var original string
	if err := db.QueryRow(`SELECT MediaURLs FROM sms_mailbox_backing WHERE ID = ?`, id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"list", "detail", "content"} {
		for _, change := range []string{"account", "revoked", "ownership", "revoked-corrupt", "deleted"} {
			t.Run(kind+"/"+change, func(t *testing.T) {
				if _, err := db.Exec(`UPDATE service_tokens SET Revoked = 0, Expires = ? WHERE ID = ?`, time.Now().Add(time.Hour).UnixMilli(), f.viewerID); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, f.env, id); err != nil {
					t.Fatal(err)
				}
				media := original
				if change == "revoked-corrupt" {
					media = "synthetic-private-corrupt"
				}
				if _, err := db.Exec(`UPDATE sms_mailbox_backing SET AccountSID = ?, MediaURLs = ? WHERE ID = ?`, account, media, id); err != nil {
					t.Fatal(err)
				}
				armed.Store(true)
				responses := make(chan *httptest.ResponseRecorder, 1)
				query := ""
				if kind == "list" {
					// Even an empty filtered result must recheck ownership and access.
					query = "DateCreated=2099-01-01"
				}
				go func() { responses <- mediaRequest(f, account, id, sid, query, f.viewer, f.env, kind) }()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("media read did not pause")
				}
				switch change {
				case "account":
					_, err = db.Exec(`UPDATE sms_mailbox_backing SET AccountSID = 'ACother' WHERE ID = ?`, id)
				case "ownership":
					_, err = db.Exec(`UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, f.other, id)
				case "deleted":
					_, err = db.Exec(`DELETE FROM sms_mailbox_backing WHERE ID = ?`, id)
				default:
					_, err = db.Exec(`UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, f.viewerID)
				}
				if err != nil {
					release <- struct{}{}
					t.Fatal(err)
				}
				release <- struct{}{}
				select {
				case response := <-responses:
					if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), secret) || strings.Contains(response.Body.String(), "synthetic-private-corrupt") || strings.Contains(response.Body.String(), "application/x-private-declaration") {
						t.Fatalf("%s during %s returned %d or exposed data", change, kind, response.Code)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("media read did not finish")
				}
				if change == "deleted" {
					if _, err := db.Exec(`INSERT INTO sms_mailbox_backing SELECT * FROM media_test_backup`); err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec(`INSERT OR REPLACE INTO message_ownership (Kind, RecordID, EnvironmentID) VALUES ('sms', ?, ?)`, id, f.env); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked = 0, Expires = ? WHERE ID = ?`, time.Now().Add(time.Hour).UnixMilli(), f.viewerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sms_mailbox_backing SET AccountSID = ?, MediaURLs = ? WHERE ID = ?`, account, original, id); err != nil {
		t.Fatal(err)
	}
	if w := mediaRequest(f, account, id, sid, "", f.viewer, f.env, "detail"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"declared_content_type":"application/x-private-declaration"`) {
		t.Fatal("media declaration did not recover after scope was restored")
	}
}
