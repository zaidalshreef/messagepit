package postmark

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestPostmarkApplicationTags(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLog, oldPlus, oldUsername := config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus, config.TagsUsername
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus, config.TagsUsername = oldKey, oldLog, oldPlus, oldUsername
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "application-tags.db"), "", mode == "local", mode == "open", 0
			config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus, config.TagsUsername = "", true, false, false
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var env, other, writer, viewer string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic tags")
				if err != nil {
					t.Fatal(err)
				}
				for index, target := range []*string{&env, &other} {
					project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", index))
					if err != nil {
						t.Fatal(err)
					}
					environments, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(environments) != 1 {
						t.Fatal("missing environment")
					}
					*target = environments[0].ID
				}
			}
			if mode == "local" {
				_, writer, _ = storage.IssueServiceToken(ctx, env, "synthetic writer", access.Developer, time.Hour)
				_, viewer, _ = storage.IssueServiceToken(ctx, env, "synthetic viewer", access.Viewer, time.Hour)
				if writer == "" || viewer == "" {
					t.Fatal("missing synthetic credentials")
				}
			}
			request := func(batch bool, payload any, secret, environment string) *httptest.ResponseRecorder {
				t.Helper()
				data, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(http.MethodPost, "/email", bytes.NewReader(data))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", "application/json")
				if secret != "" {
					r.Header.Set("X-Postmark-Server-Token", secret)
				}
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				w := httptest.NewRecorder()
				if batch {
					CreateBatch(w, r)
				} else {
					CreateMessage(w, r)
				}
				return w
			}
			message := func(subject string, tag any) map[string]any {
				return map[string]any{"From": "sender@example.test", "To": "recipient+autotag@example.test", "Subject": subject, "TextBody": "Synthetic body", "Tag": tag}
			}
			list := func(environment string) []storage.MessageSummary {
				t.Helper()
				var messages []storage.MessageSummary
				var err error
				if mode == "standalone" {
					messages, err = storage.List(0, 0, 100)
				} else {
					messages, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
				}
				if err != nil {
					t.Fatal(err)
				}
				return messages
			}
			literal := "  مرحبا / <literal>  "
			if w := request(false, message("Literal", literal), writer, env); w.Code != http.StatusOK {
				t.Fatalf("literal tag returned %d", w.Code)
			}
			for _, item := range []struct{ subject, tag string }{{"Upper", "Case"}, {"Lower", "case"}, {"Long", strings.Repeat("ش", 1000)}} {
				if w := request(false, message(item.subject, item.tag), writer, env); w.Code != http.StatusOK {
					t.Fatalf("tagged send returned %d", w.Code)
				}
			}
			for _, item := range list(env) {
				wanted := map[string]string{"Literal": literal, "Upper": "Case", "Lower": "case", "Long": strings.Repeat("ش", 1000)}[item.Subject]
				if wanted == "" || !slices.Contains(item.Tags, wanted) {
					t.Fatalf("captured tag did not retain its value for %s", item.Subject)
				}
				if mode == "standalone" && !slices.Contains(item.Tags, "autotag") {
					t.Fatal("legacy automatic tag was lost")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte(wanted)) {
					t.Fatal("API tag unexpectedly altered raw email")
				}
			}
			if len(list(env)) != 4 {
				t.Fatal("tagged sends were not captured")
			}
			if mode != "standalone" && len(list(other)) != 0 {
				t.Fatal("tagged capture escaped its environment")
			}
			if mode == "local" && request(false, message("Denied", "denied"), viewer, env).Code != http.StatusUnauthorized {
				t.Fatal("viewer could create a tagged capture")
			}
			for _, invalid := range []any{123, true, map[string]string{"tag": "value"}, "\n", "   ", strings.Repeat("x", 1001)} {
				if w := request(false, message("Invalid", invalid), writer, env); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("invalid tag returned %d", w.Code)
				}
			}
			for _, empty := range []any{nil, ""} {
				if w := request(false, message("No tag", empty), writer, env); w.Code != http.StatusOK {
					t.Fatalf("empty tag returned %d", w.Code)
				}
			}
			batch := []any{message("Batch one", "one"), message("Batch invalid", strings.Repeat("x", 1001)), message("Batch two", "two")}
			w := request(true, batch, writer, env)
			var outcomes []struct{ ErrorCode int }
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &outcomes) != nil || len(outcomes) != 3 || outcomes[0].ErrorCode != 0 || outcomes[1].ErrorCode == 0 || outcomes[2].ErrorCode != 0 {
				t.Fatal("batch tag results were not ordered")
			}
			batchSeen := 0
			for _, item := range list(env) {
				if expected, ok := map[string]string{"Batch one": "one", "Batch two": "two"}[item.Subject]; ok {
					if !slices.Contains(item.Tags, expected) {
						t.Fatal("a batch tag was attached to the wrong message")
					}
					batchSeen++
				}
			}
			if batchSeen != 2 {
				t.Fatal("batch captures were missing")
			}
			before := len(list(env))
			database, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			counts := func() map[string]int {
				t.Helper()
				result := make(map[string]int)
				for _, table := range []string{"mailbox", "mailbox_data", "message_tags", "tags", "message_ownership"} {
					var count int
					if err := database.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
						t.Fatal(err)
					}
					result[table] = count
				}
				return result
			}
			beforeCounts := counts()
			if _, err := database.Exec(`CREATE TRIGGER reject_application_tag BEFORE INSERT ON message_tags BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request(false, message("Must roll back", "rollback"), writer, env); w.Code != http.StatusInternalServerError {
				t.Fatalf("tag insert failure returned %d", w.Code)
			}
			if len(list(env)) != before || !maps.Equal(counts(), beforeCounts) {
				t.Fatal("failed tag insert left a partial capture")
			}
			if _, err := database.Exec(`DROP TRIGGER reject_application_tag`); err != nil {
				t.Fatal(err)
			}
			if w := request(false, message("Recovered", "rollback"), writer, env); w.Code != http.StatusOK || len(list(env)) != before+1 {
				t.Fatal("retry after failed tag insert failed")
			}
			before = len(list(env))
			beforeCounts = counts()
			if _, err := database.Exec(`CREATE TRIGGER reject_batch_tag BEFORE INSERT ON message_tags WHEN (SELECT Name FROM tags WHERE ID = NEW.TagID) = 'batch-fail' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			failureBatch := []any{message("First in failure batch", "batch-first"), message("Second in failure batch", "batch-fail")}
			if w := request(true, failureBatch, writer, env); w.Code != http.StatusInternalServerError {
				t.Fatalf("batch tag failure returned %d", w.Code)
			}
			if mode == "standalone" {
				if len(list(env)) != before+1 {
					t.Fatal("standalone batch did not preserve its first completed capture")
				}
			} else if len(list(env)) != before || !maps.Equal(counts(), beforeCounts) {
				t.Fatal("scoped batch tag failure left partial data")
			}
			if _, err := database.Exec(`DROP TRIGGER reject_batch_tag`); err != nil {
				t.Fatal(err)
			}
			if w := request(true, failureBatch, writer, env); w.Code != http.StatusOK {
				t.Fatal("batch retry failed")
			}
			if mode == "standalone" {
				// Legacy automatic tags are applied after standalone capture. Record
				// this partial-success behavior separately from the atomic API tag.
				before = len(list(env))
				if _, err := database.Exec(`CREATE TRIGGER reject_legacy_auto_tag BEFORE INSERT ON message_tags WHEN (SELECT Name FROM tags WHERE ID = NEW.TagID) = 'autotag' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
					t.Fatal(err)
				}
				if w := request(false, message("Automatic tag failure", "retained-provider-tag"), writer, env); w.Code != http.StatusInternalServerError {
					t.Fatalf("automatic tag failure returned %d", w.Code)
				}
				messages := list(env)
				if len(messages) != before+1 {
					t.Fatal("standalone automatic tag failure did not retain the captured email")
				}
				found := false
				for _, item := range messages {
					if item.Subject == "Automatic tag failure" {
						found = slices.Contains(item.Tags, "retained-provider-tag") && !slices.Contains(item.Tags, "autotag")
					}
				}
				if !found {
					t.Fatal("standalone partial capture did not retain the application tag")
				}
				if _, err := database.Exec(`DROP TRIGGER reject_legacy_auto_tag`); err != nil {
					t.Fatal(err)
				}
				if w := request(false, message("Automatic tag recovered", "new-provider-tag"), writer, env); w.Code != http.StatusOK {
					t.Fatal("standalone automatic tagging did not recover")
				}
			}
			if mode == "local" {
				before = len(list(env))
				beforeCounts = counts()
				if _, err := database.Exec(`CREATE TRIGGER revoke_during_application_tag AFTER INSERT ON message_tags BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if w := request(false, message("Revoked", "revoked"), writer, env); w.Code != http.StatusUnauthorized {
					t.Fatalf("revoked tagged send returned %d", w.Code)
				}
				if len(list(env)) != before || !maps.Equal(counts(), beforeCounts) {
					t.Fatal("revoked tag insert left a partial capture")
				}
				if _, err := database.Exec(`DROP TRIGGER revoke_during_application_tag`); err != nil {
					t.Fatal(err)
				}
				if w := request(false, message("After revocation rollback", "recovered"), writer, env); w.Code != http.StatusOK {
					t.Fatal("revocation rollback did not recover")
				}
			}
		})
	}
}
