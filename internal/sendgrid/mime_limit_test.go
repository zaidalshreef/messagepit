package sendgrid

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestCreateMessageBoundsContentParts(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "workspace"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "sendgrid-limit.db"), "", false, mode == "workspace", 0
			setup()
			defer storage.Close()
			parts := make([]map[string]string, 1001)
			for i := range parts {
				parts[i] = map[string]string{"type": "text/plain", "value": "synthetic"}
			}
			response := makeRequest(t, validPayload(t, map[string]any{"content": parts}), "")
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "too many content parts") {
				t.Fatalf("excess content parts returned HTTP %d: %s", response.Code, response.Body.String())
			}
			if got := storage.CountTotal(); got != 0 {
				t.Fatalf("rejected request stored %d messages", got)
			}
			response = makeRequest(t, validPayload(t, map[string]any{"content": parts[:1000]}), "")
			if response.Code != http.StatusAccepted || storage.CountTotal() != 1 {
				t.Fatalf("content at the limit was not captured: HTTP %d", response.Code)
			}
		})
	}
}

func TestCreateMessageRejectsNestedExcessMIMEParts(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	var nested strings.Builder
	for i := 0; i < 1001; i++ {
		nested.WriteString("--inner\r\nContent-Type: text/plain\r\n\r\nsynthetic\r\n")
	}
	nested.WriteString("--inner--\r\n")
	for _, mode := range []string{"standalone", "workspace"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "sendgrid-nested-limit.db"), "", false, mode == "workspace", 0
			setup()
			defer storage.Close()
			content := []map[string]string{{"type": "multipart/mixed; boundary=inner", "value": nested.String()}}
			response := makeRequest(t, validPayload(t, map[string]any{"content": content}), "")
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "too many MIME parts") {
				t.Fatalf("excess nested MIME parts returned HTTP %d: %s", response.Code, response.Body.String())
			}
			if got := storage.CountTotal(); got != 0 {
				t.Fatalf("rejected request stored %d messages", got)
			}
		})
	}
}
