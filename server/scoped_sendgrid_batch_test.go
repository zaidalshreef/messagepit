package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScopedSendGridBatchRollsBackOnLaterStorageFailure(t *testing.T) {
	oldDB, oldTenant, oldWAL := config.Database, config.TenantID, config.DisableWAL
	oldLocal, oldOpen, oldMax := config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldWAL
		config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldLocal, oldOpen, oldMax
	})
	for _, mode := range []string{"local-account", "open-workspace"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "sendgrid-batch.db"))
			config.TenantID, config.DisableWAL = "", false
			config.LocalAuth, config.OpenWorkspace = mode == "local-account", mode == "open-workspace"
			setup()
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic batch")
			if err != nil {
				t.Fatal(err)
			}
			var environments []string
			for _, name := range []string{"Visible", "Other"} {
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
			_, secret, err := storage.IssueServiceToken(ctx, environments[0], "writer", access.Developer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			const flow, owner = "sendgrid-batch", "synthetic-owner"
			observation, err := storage.CreateCorrelationObservation(ctx, environments[0], flow, owner)
			if err != nil {
				t.Fatal(err)
			}
			events, stop, err := scopedevents.SubscribeCaptures(environments[0])
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			otherDB, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer otherDB.Close()
			trigger := `CREATE TRIGGER reject_second_batch_message BEFORE INSERT ON mailbox WHEN instr(NEW.Metadata, 'second@example.test') > 0 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`
			if _, err := otherDB.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			payload := `{"from":{"email":"sender@example.test"},"subject":"Synthetic batch","custom_args":{"scenario":"global-synthetic"},"personalizations":[{"to":[{"email":"first@example.test"},{"email":"second@example.test"}],"cc":[{"email":"first-copy@example.test"}],"bcc":[{"email":"first-blind@example.test"}],"custom_args":{"notification_id":"first-group","scenario":"first-personalized"}},{"to":[{"email":"third@example.test"}],"cc":[{"email":"third-copy@example.test"}],"bcc":[{"email":"third-blind@example.test"}],"custom_args":{"notification_id":"third-group"}}],"content":[{"type":"text/plain","value":"Synthetic body"}]}`
			request := func(body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set(storage.CorrelationHeader, flow)
				if config.OpenWorkspace {
					r.Header.Set(serviceauth.OpenEnvironmentHeader, environments[0])
				} else {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				w := httptest.NewRecorder()
				sendgrid.CreateMessage(w, r)
				return w
			}
			if response := request(payload); response.Code != http.StatusInternalServerError {
				t.Fatalf("injected failure returned %d", response.Code)
			}
			items, err := storage.ListEnvironmentMessages(environments[0], 0, 0, 20)
			if err != nil || len(items) != 0 {
				t.Fatalf("failed batch left %d captured emails: %v", len(items), err)
			}
			var dataRows int
			if err := otherDB.QueryRow(`SELECT COUNT(*) FROM mailbox_data`).Scan(&dataRows); err != nil || dataRows != 0 {
				t.Fatalf("failed batch left %d message bodies: %v", dataRows, err)
			}
			got, err := storage.GetCorrelationObservation(ctx, environments[0], flow, owner, observation.ID)
			if err != nil || got.Email {
				t.Fatalf("failed batch changed the observation: %+v, %v", got, err)
			}
			select {
			case <-events:
				t.Fatal("failed batch published a capture event")
			default:
			}
			if _, err := otherDB.Exec(`DROP TRIGGER reject_second_batch_message`); err != nil {
				t.Fatal(err)
			}
			if response := request(payload); response.Code != http.StatusAccepted {
				t.Fatalf("batch retry returned %d", response.Code)
			}
			items, err = storage.ListEnvironmentMessages(environments[0], 0, 0, 20)
			if err != nil || len(items) != 3 {
				t.Fatalf("committed batch has %d messages: %v", len(items), err)
			}
			wanted := map[string]bool{"first@example.test": true, "second@example.test": true, "third@example.test": true}
			for _, item := range items {
				if len(item.To) != 1 || !wanted[item.To[0].Address] {
					t.Fatal("batch lost or duplicated a recipient")
				}
				copyAddress, blindAddress, notification := "first-copy@example.test", "first-blind@example.test", "first-group"
				if item.To[0].Address == "third@example.test" {
					copyAddress, blindAddress, notification = "third-copy@example.test", "third-blind@example.test", "third-group"
				}
				if len(item.Cc) != 1 || item.Cc[0].Address != copyAddress || len(item.Bcc) != 1 || item.Bcc[0].Address != blindAddress || item.Username != "sendgrid" {
					t.Fatal("batch lost personalization metadata")
				}
				message, err := storage.ReadMessage(item.ID)
				scenario := "first-personalized"
				if item.To[0].Address == "third@example.test" {
					scenario = "global-synthetic"
				}
				if err != nil || message.CaptureMetadata["scenario"] != scenario || message.CaptureMetadata["notification_id"] != notification || message.CaptureMetadataUnavailable {
					t.Fatalf("personalized application metadata was lost: %v", err)
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || !strings.Contains(string(raw), "X-Notification-Id: "+notification) || strings.Contains(string(raw), blindAddress) {
					t.Fatalf("batch lost personalized headers: %v", err)
				}
				delete(wanted, item.To[0].Address)
			}
			if len(wanted) != 0 {
				t.Fatal("batch did not preserve every recipient")
			}
			matches, count, err := storage.SearchEnvironmentMessages(environments[0], "first-personalized", "", 0, 0, 20)
			if err != nil || count != 2 || len(matches) != 2 {
				t.Fatalf("scoped metadata search returned %d results: %v", count, err)
			}
			_, count, err = storage.SearchEnvironmentMessages(environments[1], "first-personalized", "", 0, 0, 20)
			if err != nil || count != 0 {
				t.Fatalf("metadata search crossed environments: %d %v", count, err)
			}
			records, err := storage.ListCorrelatedRecords(ctx, environments[0], flow)
			if err != nil || len(records) != 3 {
				t.Fatalf("committed batch correlation count=%d error=%v", len(records), err)
			}
			got, err = storage.GetCorrelationObservation(ctx, environments[0], flow, owner, observation.ID)
			if err != nil || !got.Email {
				t.Fatalf("committed batch did not update observation: %+v, %v", got, err)
			}
			for range 3 {
				select {
				case event := <-events:
					if event.Kind != "email" {
						t.Fatal("batch published the wrong kind of event")
					}
				default:
					t.Fatal("committed batch did not publish every capture event")
				}
			}
			other, err := storage.ListEnvironmentMessages(environments[1], 0, 0, 20)
			if err != nil || len(other) != 0 {
				t.Fatal("batch crossed into another environment")
			}
			unsupported := `{"from":{"email":"sender@example.test"},"subject":"Synthetic unusual metadata","personalizations":[{"to":[{"email":"unusual@example.test"}]}],"custom_args":{"synthetic":"before\u0000after"},"content":[{"type":"text/plain","value":"Synthetic body"}]}`
			if response := request(unsupported); response.Code != http.StatusAccepted {
				t.Fatalf("previously accepted custom argument returned %d", response.Code)
			}
			items, _, err = storage.SearchEnvironmentMessages(environments[0], "subject:Synthetic unusual metadata", "", 0, 0, 20)
			if err != nil || len(items) != 1 {
				t.Fatalf("unusual argument capture was lost: %v", err)
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
				t.Fatalf("unusual argument was not identified as unavailable: %v", err)
			}
		})
	}
}

func TestScopedSendGridBatchLimitsRejectBeforeCapture(t *testing.T) {
	oldDB, oldTenant, oldWAL := config.Database, config.TenantID, config.DisableWAL
	oldLocal, oldOpen, oldMax := config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldWAL
		config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "sendgrid-limits.db"))
	config.TenantID, config.DisableWAL, config.LocalAuth, config.OpenWorkspace = "", false, true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic limits")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	_, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	request := func(personalizations []map[string]any, content string) int {
		t.Helper()
		payload, err := json.Marshal(map[string]any{
			"from": map[string]string{"email": "sender@example.test"}, "subject": "Synthetic limits",
			"personalizations": personalizations, "content": []map[string]string{{"type": "text/plain", "value": content}},
		})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(string(payload)))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		sendgrid.CreateMessage(w, r)
		return w.Code
	}
	to := []map[string]string{{"email": "primary@example.test"}}
	bcc := make([]map[string]string, 1000)
	for i := range bcc {
		bcc[i] = map[string]string{"email": fmt.Sprintf("bcc-%d@example.test", i)}
	}
	if status := request([]map[string]any{{"to": to, "bcc": bcc[:999]}}, "Synthetic"); status != http.StatusAccepted {
		t.Fatalf("1,000 recipients returned %d", status)
	}
	if status := request([]map[string]any{{"to": to, "bcc": bcc}}, "Synthetic"); status != http.StatusBadRequest {
		t.Fatalf("1,001 recipients returned %d", status)
	}
	personalizations := make([]map[string]any, 1001)
	for i := range personalizations {
		personalizations[i] = map[string]any{"to": to}
	}
	if status := request(personalizations, "Synthetic"); status != http.StatusBadRequest {
		t.Fatalf("1,001 personalizations returned %d", status)
	}
	manyTo := make([]map[string]string, 5)
	for i := range manyTo {
		manyTo[i] = map[string]string{"email": fmt.Sprintf("recipient-%d@example.test", i)}
	}
	if status := request([]map[string]any{{"to": manyTo}}, strings.Repeat("x", 7<<20)); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized expanded batch returned %d", status)
	}
	items, err := storage.ListEnvironmentMessages(envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("rejected batches changed capture count: %d, %v", len(items), err)
	}
	fullBatch := make([]map[string]string, 1000)
	for i := range fullBatch {
		fullBatch[i] = map[string]string{"email": fmt.Sprintf("to-%d@example.test", i)}
	}
	if status := request([]map[string]any{{"to": fullBatch}}, "Synthetic"); status != http.StatusAccepted {
		t.Fatalf("1,000 To recipients returned %d", status)
	}
	items, err = storage.ListEnvironmentMessages(envs[0].ID, 0, 0, 1100)
	if err != nil || len(items) != 1001 {
		t.Fatalf("1,000-recipient batch produced %d total captures: %v", len(items), err)
	}
}
