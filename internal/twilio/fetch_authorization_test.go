package twilio

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"modernc.org/sqlite"
)

var fetchGateNumber atomic.Uint64

func TestFetchRechecksRevocationAndOwnershipAfterReading(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("twilio_fetch_gate_%d", fetchGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic fetch gate timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldWAL := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = oldDB, oldTenant, oldLocal, oldOpen, oldWAL
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.DisableWAL = filepath.Join(t.TempDir(), "fetch-auth.db"), "", true, false, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic fetch authorization")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"Allowed", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("environment: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	reader, secret, err := storage.IssueServiceToken(ctx, environments[0], "synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	writer, writerSecret, err := storage.IssueServiceToken(ctx, environments[0], "synthetic writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const account, marker = "ACsynthetic", "private-fetch-marker"
	id, err := storage.StoreTwilioSMS(ctx, environments[0], nil, "", false, storage.SMSMessage{From: "sender", To: "recipient", Body: marker, AccountSID: account})
	if err != nil {
		t.Fatal(err)
	}
	database := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer database.Close()
	if _, err := database.Exec(`ALTER TABLE sms_mailbox RENAME TO sms_mailbox_backing`); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW sms_mailbox AS SELECT Sort, ID, FromNumber, ToNumber, ` + function + `(Body) AS Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, Direction, OriginalSegments, FeedbackConfirmedAt, ScheduledAt, CanceledAt, ScheduledWork, ScheduledWorkNext, DeclaredMediaContentTypes, ForcedMMS, QueueState, MediaOrdinals FROM sms_mailbox_backing`
	if _, err := database.Exec(view); err != nil {
		t.Fatal(err)
	}
	var originalMedia string
	if err := database.QueryRow(`SELECT MediaURLs FROM sms_mailbox_backing WHERE ID = ?`, id).Scan(&originalMedia); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, change, restore string
		args, restoreArgs     []any
	}{
		{"revoke", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, `UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, []any{writer.ID}, []any{writer.ID}},
		{"move", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, []any{environments[1], id}, []any{environments[0], id}},
	} {
		t.Run("update-"+tc.name, func(t *testing.T) {
			armed.Store(true)
			responses := make(chan *httptest.ResponseRecorder, 1)
			go func() { responses <- updateSMSRequest(account, id, writerSecret, environments[0], "Body=") }()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("update read did not pause")
			}
			if _, err := database.Exec(tc.change, tc.args...); err != nil {
				release <- struct{}{}
				t.Fatal(err)
			}
			release <- struct{}{}
			select {
			case response := <-responses:
				if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), marker) {
					t.Fatalf("update after %s returned %d or exposed content", tc.name, response.Code)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("update did not finish")
			}
			var body string
			if err := database.QueryRow(`SELECT Body FROM sms_mailbox_backing WHERE ID = ?`, id).Scan(&body); err != nil || body != marker {
				t.Fatal("access change did not prevent redaction")
			}
			if _, err := database.Exec(tc.restore, tc.restoreArgs...); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range []struct {
		name, query string
		args        []any
		corrupt     bool
	}{
		{"revocation", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, []any{reader.ID}, false},
		{"expiry", `UPDATE service_tokens SET Expires = ? WHERE ID = ?`, []any{time.Now().Add(-time.Minute).UnixMilli(), reader.ID}, false},
		{"ownership", `UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, []any{environments[1], id}, false},
		{"revocation with unreadable data", `UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, []any{reader.ID}, true},
		{"environment removal", `DELETE FROM project_environments WHERE ID = ?`, []any{environments[0]}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := database.Exec(`UPDATE service_tokens SET Revoked = 0, Expires = ? WHERE ID = ?`, time.Now().Add(time.Hour).UnixMilli(), reader.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := database.Exec(`UPDATE message_ownership SET EnvironmentID = ? WHERE Kind = 'sms' AND RecordID = ?`, environments[0], id); err != nil {
				t.Fatal(err)
			}
			media := originalMedia
			if tc.corrupt {
				media = "private-corrupt-marker"
			}
			if _, err := database.Exec(`UPDATE sms_mailbox_backing SET MediaURLs = ? WHERE ID = ?`, media, id); err != nil {
				t.Fatal(err)
			}
			armed.Store(true)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				r := httptest.NewRequest(http.MethodGet, "/", nil)
				r.RemoteAddr = "127.0.0.1:1234"
				r.SetBasicAuth(account, secret)
				r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": id})
				w := httptest.NewRecorder()
				FetchMessage(w, r)
				result <- w
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("the synthetic capture read did not pause")
			}
			if _, err := database.Exec(tc.query, tc.args...); err != nil {
				release <- struct{}{}
				t.Fatal(err)
			}
			release <- struct{}{}
			select {
			case response := <-result:
				if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), marker) || strings.Contains(response.Body.String(), "private-corrupt-marker") {
					t.Fatalf("%s during fetch returned %d or exposed content", tc.name, response.Code)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("fetch did not finish after the read resumed")
			}
		})
	}
}
