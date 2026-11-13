package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSendGridCategoriesDoNotReduceExistingScopedBatchLimit(t *testing.T) {
	oldDB, oldTenant, oldWAL := config.Database, config.TenantID, config.DisableWAL
	oldLocal, oldOpen, oldMax := config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldWAL
		config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "sendgrid-category-budget.db"))
	config.TenantID, config.DisableWAL, config.LocalAuth, config.OpenWorkspace = "", false, false, true
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic category batch budget")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("missing synthetic environment")
	}
	recipients := make([]map[string]string, 200)
	for i := range recipients {
		recipients[i] = map[string]string{"email": fmt.Sprintf("recipient-%03d@example.test", i)}
	}
	categories := make([]string, 8)
	for i := range categories {
		categories[i] = strings.Repeat("x", 999) + string(rune('a'+i))
	}
	payload, err := json.Marshal(map[string]any{
		"from":             map[string]string{"email": "sender@example.test"},
		"subject":          "Synthetic category budget",
		"categories":       categories,
		"custom_args":      map[string]string{"synthetic": strings.Repeat("m", 1000)},
		"personalizations": []map[string]any{{"to": recipients}},
		"content":          []map[string]string{{"type": "text/plain", "value": strings.Repeat("x", 155000)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(string(payload)))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set(serviceauth.OpenEnvironmentHeader, envs[0].ID)
	w := httptest.NewRecorder()
	sendgrid.CreateMessage(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("previously acceptable batch returned %d", w.Code)
	}
	items, err := storage.ListEnvironmentMessages(envs[0].ID, 0, 0, 210)
	if err != nil || len(items) != len(recipients) {
		t.Fatalf("batch committed %d messages: %v", len(items), err)
	}
	var available, unavailable bool
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if message.CaptureMetadataUnavailable || message.CaptureMetadata["synthetic"] != strings.Repeat("m", 1000) {
			t.Fatal("category indexing displaced previously representable metadata")
		}
		if message.CaptureTagsUnavailable {
			if len(message.Tags) != 0 {
				t.Fatal("unavailable categories were partially represented")
			}
			raw, err := storage.GetMessageRaw(item.ID)
			if err != nil || !strings.Contains(string(raw), `"category"`) || !strings.Contains(string(raw), categories[0]) {
				t.Fatal("the original categories were not retained")
			}
			unavailable = true
		} else if len(message.Tags) == len(categories) {
			available = true
		}
	}
	if !available || !unavailable {
		t.Fatal("the boundary case did not exercise both category outcomes")
	}
}
