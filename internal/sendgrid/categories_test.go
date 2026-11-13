package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSendGridCategoriesAppearAsEmailTags(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLog, oldPlus := config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = oldKey, oldLog, oldPlus
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "categories.db"), "", mode == "local", mode == "open", 0
			config.TagsDisablePlus = true
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, other, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic category tests")
				if err != nil {
					t.Fatal(err)
				}
				for index, name := range []string{"Allowed", "Other"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					environments, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(environments) != 1 {
						t.Fatal("missing synthetic environment")
					}
					if index == 0 {
						environment = environments[0].ID
					} else {
						other = environments[0].ID
					}
				}
				if mode == "local" {
					_, value, err := storage.IssueServiceToken(ctx, environment, "synthetic category client", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					secret = value
				}
			}
			categories := []string{"Flow", "flow", "مرحبا / <literal>"}
			payload := validPayload(t, map[string]any{
				"categories": categories,
				"personalizations": []map[string]any{
					{"to": []map[string]string{{"email": "first@example.test"}}},
					{"to": []map[string]string{{"email": "second@example.test"}}},
				},
			})
			r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(payload))
			r.RemoteAddr = "127.0.0.1:1234"
			if mode == "open" {
				r.Header.Set("X-DevLab-Environment", environment)
			}
			if secret != "" {
				r.Header.Set("Authorization", "Bearer "+secret)
			}
			w := httptest.NewRecorder()
			CreateMessage(w, r)
			if w.Code != http.StatusAccepted {
				t.Fatalf("capture returned %d", w.Code)
			}
			var messages []storage.MessageSummary
			var err error
			if mode == "standalone" {
				messages, err = storage.List(0, 0, 100)
			} else {
				messages, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
			}
			if err != nil || len(messages) != 2 {
				t.Fatalf("expected two captures: %v", err)
			}
			for _, message := range messages {
				if len(message.Tags) != len(categories) {
					t.Fatalf("categories missing from tags: %v", message.Tags)
				}
				for _, category := range categories {
					if !slices.Contains(message.Tags, category) {
						t.Fatalf("category %q missing from tags", category)
					}
				}
				stored, err := storage.ReadMessage(message.ID)
				if err != nil || stored.CaptureTagsUnavailable {
					t.Fatal("valid categories were marked unavailable")
				}
				raw, err := storage.GetMessageRaw(message.ID)
				if err != nil {
					t.Fatal(err)
				}
				original, _ := mailevents.ParseSMTPAPI(headerValue(t, string(raw), mailevents.SMTPAPIHeader))
				if !reflect.DeepEqual(original, categories) {
					t.Fatal("original compatibility header changed")
				}
			}
			quoted, _ := json.Marshal(categories[2])
			query := "tag-exact:" + string(quoted)
			var matches []storage.MessageSummary
			if mode == "standalone" {
				matches, _, err = storage.Search(query, "", 0, 0, 100)
			} else {
				matches, _, err = storage.SearchEnvironmentMessages(environment, query, "", 0, 0, 100)
				if hidden, _, hiddenErr := storage.SearchEnvironmentMessages(other, query, "", 0, 0, 100); hiddenErr != nil || len(hidden) != 0 {
					t.Fatal("category filter crossed environments")
				}
			}
			if err != nil || len(matches) != 2 {
				t.Fatal("category tags did not match the exact filter")
			}
		})
	}
}

func TestSendGridUnrepresentableCategoriesRemainCapturable(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLog, oldPlus := config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = oldKey, oldLog, oldPlus
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "category-boundaries.db"), "", false, false, 0
	config.TagsDisablePlus = true
	setup()
	defer storage.Close()
	twenty := make([]string, 20)
	for i := range twenty {
		twenty[i] = fmt.Sprintf("tag-%02d", i)
	}
	large := make([]string, 8)
	for i := range large {
		large[i] = strings.Repeat("ش", 999) + string(rune('ا'+i))
	}
	for _, tc := range []struct {
		name        string
		categories  []string
		unavailable bool
	}{
		{"empty", nil, false},
		{"twenty", twenty, false},
		{"total limit", large, false},
		{"blank", []string{""}, true},
		{"whitespace", []string{"  "}, true},
		{"duplicate", []string{"repeated", "repeated"}, true},
		{"control", []string{"before\x00after"}, true},
		{"long", []string{strings.Repeat("x", 1001)}, true},
		{"many", append(append([]string{}, twenty...), "extra"), true},
		{"too large", append(append([]string{}, large...), "extra"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := validPayload(t, map[string]any{"subject": tc.name, "categories": tc.categories})
			if response := makeRequest(t, payload, ""); response.Code != http.StatusAccepted {
				t.Fatalf("previously accepted categories returned %d", response.Code)
			}
			items := listMessages(t)
			index := slices.IndexFunc(items, func(item storage.MessageSummary) bool { return item.Subject == tc.name })
			if index < 0 {
				t.Fatal("accepted message was not captured")
			}
			message, err := storage.ReadMessage(items[index].ID)
			if err != nil || message.CaptureTagsUnavailable != tc.unavailable {
				t.Fatal("category availability was not retained")
			}
			if tc.unavailable && len(message.Tags) != 0 {
				t.Fatal("unrepresentable categories were partially represented")
			}
			if !tc.unavailable && len(message.Tags) != len(tc.categories) {
				t.Fatal("valid categories were not all indexed")
			}
			if len(tc.categories) > 0 {
				raw, err := storage.GetMessageRaw(items[index].ID)
				if err != nil {
					t.Fatal(err)
				}
				original, _ := mailevents.ParseSMTPAPI(headerValue(t, string(raw), mailevents.SMTPAPIHeader))
				if !reflect.DeepEqual(original, tc.categories) {
					t.Fatal("category fallback changed the original header")
				}
			}
		})
	}
	before := storage.CountTotal()
	if w := makeRequest(t, validPayload(t, map[string]any{"categories": "not-an-array"}), ""); w.Code != http.StatusBadRequest || storage.CountTotal() != before {
		t.Fatal("invalid category JSON created a capture")
	}
}

func TestSendGridCategoryCaptureFailureAndRecovery(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLog, oldPlus := config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = oldKey, oldLog, oldPlus
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "category-failure.db"), "", mode == "local", mode == "open", 0
			config.TagsDisablePlus = true
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, secret, viewer string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic category rollback")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Allowed")
				if err != nil {
					t.Fatal(err)
				}
				envs, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(envs) != 1 {
					t.Fatal("missing synthetic environment")
				}
				environment = envs[0].ID
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, environment, "writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					_, viewer, err = storage.IssueServiceToken(ctx, environment, "viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			payload := validPayload(t, map[string]any{
				"categories": []string{"synthetic-category"},
				"subject":    "Synthetic -name-",
				"content":    []map[string]string{{"type": "text/plain", "value": "Hello -name-"}},
				"personalizations": []map[string]any{{"substitutions": map[string]string{"-name-": "value"}, "to": []map[string]string{
					{"email": "first@example.test"}, {"email": "second@example.test"},
				}}},
			})
			send := func(credential string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(payload))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if mode == "local" {
					r.Header.Set("Authorization", "Bearer "+credential)
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			counts := func() []int {
				t.Helper()
				var result []int
				for _, table := range []string{"mailbox", "mailbox_data", "tags", "message_tags", "message_ownership", "capture_correlations"} {
					var count int
					if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
						t.Fatal(err)
					}
					result = append(result, count)
				}
				return result
			}
			if mode == "local" && (send(viewer).Code != http.StatusUnauthorized || storage.CountTotal() != 0) {
				t.Fatal("viewer credential captured a tagged email")
			}
			trigger := `CREATE TRIGGER reject_second_tag BEFORE INSERT ON message_tags WHEN (SELECT COUNT(*) FROM message_tags) > 0 BEGIN SELECT RAISE(ABORT, 'synthetic category failure'); END`
			if _, err := db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			w := send(secret)
			if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "synthetic category failure") {
				t.Fatal("injected failure did not return a redacted storage error")
			}
			want := []int{0, 0, 0, 0, 0, 0}
			if mode == "standalone" {
				want = []int{1, 1, 1, 1, 0, 0}
			}
			if !reflect.DeepEqual(counts(), want) {
				t.Fatal("tag failure left an unexpected partial capture")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_second_tag`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				if _, err := db.Exec(`CREATE TRIGGER revoke_during_tags AFTER INSERT ON message_tags BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
					t.Fatal(err)
				}
				if response := send(secret); response.Code != http.StatusUnauthorized || !reflect.DeepEqual(counts(), want) {
					t.Fatal("in-flight token revocation did not roll back the category batch")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_during_tags`); err != nil {
					t.Fatal(err)
				}
			}
			if response := send(secret); response.Code != http.StatusAccepted {
				t.Fatal("tagged capture did not recover")
			}
			expected := uint64(2)
			if mode == "standalone" {
				expected = 3
			}
			if storage.CountTotal() != expected {
				t.Fatal("retry stored an unexpected number of messages")
			}
		})
	}
}
