package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

var combinedSnapshotFunctionNumber atomic.Uint64

func TestCombinedSearchUsesOneSnapshot(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	function := fmt.Sprintf("devlab_combined_snapshot_gate_%d", combinedSnapshotFunctionNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		enterOnce.Do(func() { close(entered) })
		select {
		case <-release:
			return args[0], nil
		case <-time.After(8 * time.Second):
			return nil, fmt.Errorf("combined snapshot gate timed out")
		}
	}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldTenant, oldDisableWAL := config.Database, config.TenantID, config.DisableWAL
	t.Cleanup(func() { config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldDisableWAL })
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "combined-snapshot.db"))
	config.TenantID, config.DisableWAL = "", false
	setup()
	defer storage.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	group, err := storage.CreateGroup(ctx, "Combined snapshot")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", subject); err != nil {
			t.Fatal(err)
		}
	}
	var environments []string
	for _, name := range []string{"authorized", "other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "authorized" {
			if err := storage.GrantProjectRole(ctx, project.ID, "test-issuer", "alice", access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("project environment: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	store := func(env, version string) (string, string, string) {
		t.Helper()
		message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: " + version + "\r\n\r\nsnapshot-marker")
		email, err := storage.StoreInEnvironment(ctx, env, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		sms, err := storage.StoreSMSInEnvironment(ctx, env, "a", "b", "snapshot-marker "+version, "", "")
		if err != nil {
			t.Fatal(err)
		}
		hook, err := storage.StoreWebhookInEnvironment(ctx, env, "POST", "/snapshot-marker/"+version, "", nil, []byte("synthetic"), "text/plain", "")
		if err != nil {
			t.Fatal(err)
		}
		return email, sms, hook
	}
	email, sms, hook := store(environments[0], "VersionOne")
	store(environments[1], "OtherProject")
	router := apiRoutes()
	request := func(subject string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+environments[0]+"/search?query=snapshot-marker", nil)
		r = r.WithContext(websession.WithPrincipal(ctx, websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if denied := request("bob"); denied.Code != http.StatusNotFound {
		t.Fatalf("ungranted search returned %d", denied.Code)
	}
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`ALTER TABLE mailbox RENAME TO mailbox_snapshot_backing`); err != nil {
		t.Fatal(err)
	}
	view := `CREATE VIEW mailbox AS SELECT Created, ID, MessageID, ` + function + `(Subject) AS Subject, Metadata, Size, Inline, Attachments, Read, Snippet, SearchText FROM mailbox_snapshot_backing`
	if _, err := database.Exec(view); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request("alice") }()
	defer releaseOnce.Do(func() { close(release) })
	select {
	case <-entered:
	case result := <-done:
		t.Fatalf("search ended before reaching the snapshot gate: HTTP %d", result.Code)
	case <-ctx.Done():
		t.Fatal("search did not reach the snapshot gate")
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, query := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE mailbox_snapshot_backing SET Subject = ? WHERE ID = ?`, []any{"VersionTwo", email}},
		{`UPDATE sms_mailbox SET Body = ? WHERE ID = ?`, []any{"snapshot-marker VersionTwo", sms}},
		{`UPDATE webhook_requests SET Path = ? WHERE ID = ?`, []any{"/snapshot-marker/VersionTwo", hook}},
	} {
		updated, err := tx.ExecContext(ctx, query.sql, query.args...)
		if err != nil {
			t.Fatal(err)
		}
		if count, err := updated.RowsAffected(); err != nil || count != 1 {
			t.Fatalf("synthetic update affected %d rows: %v", count, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	releaseOnce.Do(func() { close(release) })
	assertVersion := func(w *httptest.ResponseRecorder, version string) {
		t.Helper()
		var result struct {
			Email struct {
				Messages []storage.MessageSummary `json:"messages"`
				Total    int                      `json:"total"`
			} `json:"email"`
			SMS struct {
				Messages []storage.SMSMessageSummary `json:"messages"`
				Total    int                         `json:"total"`
			} `json:"sms"`
			Webhooks struct {
				Messages []storage.WebhookRequestSummary `json:"messages"`
				Total    int                             `json:"total"`
			} `json:"webhooks"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("combined search returned HTTP %d or invalid JSON", w.Code)
		}
		if result.Email.Total != 1 || len(result.Email.Messages) != 1 || result.SMS.Total != 1 || len(result.SMS.Messages) != 1 || result.Webhooks.Total != 1 || len(result.Webhooks.Messages) != 1 {
			t.Fatalf("combined search returned incorrect counts for the authorized environment")
		}
		if result.Email.Messages[0].Subject != version || result.SMS.Messages[0].Body != "snapshot-marker "+version || result.Webhooks.Messages[0].Path != "/snapshot-marker/"+version {
			t.Errorf("combined search mixed channel versions: email=%q SMS=%q webhook=%q", result.Email.Messages[0].Subject, result.SMS.Messages[0].Body, result.Webhooks.Messages[0].Path)
		}
	}
	select {
	case result := <-done:
		assertVersion(result, "VersionOne")
	case <-ctx.Done():
		t.Fatal("combined search did not finish")
	}
	assertVersion(request("alice"), "VersionTwo")
}
