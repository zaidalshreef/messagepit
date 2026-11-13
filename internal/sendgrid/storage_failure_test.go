package sendgrid

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestStandaloneStorageFailureReturnsErrorAndStopsBatch(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, tc := range []struct {
		name    string
		trigger string
		stored  uint64
	}{
		{"first capture", `CREATE TRIGGER reject_capture BEFORE INSERT ON mailbox_data BEGIN SELECT RAISE(ABORT, 'synthetic storage failure'); END`, 0},
		{"second recipient", `CREATE TRIGGER reject_capture BEFORE INSERT ON mailbox WHEN instr(NEW.Metadata, 'two@example.test') > 0 BEGIN SELECT RAISE(ABORT, 'synthetic storage failure'); END`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "sendgrid-failure.db"), "", false, false, 0
			setup()
			defer storage.Close()
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(tc.trigger); err != nil {
				t.Fatal(err)
			}
			payload := validPayload(t, map[string]any{
				"subject":          "Synthetic -name-",
				"personalizations": []map[string]any{{"substitutions": map[string]string{"-name-": "value"}, "to": []map[string]string{{"email": "one@example.test"}, {"email": "two@example.test"}, {"email": "three@example.test"}}}},
			})
			response := makeRequest(t, payload, "")
			if response.Code != http.StatusInternalServerError {
				t.Errorf("storage failure returned %d, want 500", response.Code)
			}
			if response.Code == http.StatusInternalServerError {
				assertJSONError(t, response)
				if strings.Contains(response.Body.String(), "synthetic storage failure") || strings.Contains(response.Body.String(), "example.test") {
					t.Error("error response disclosed storage details or recipient")
				}
			}
			if count := storage.CountTotal(); count != tc.stored {
				t.Errorf("failure left %d captures, want %d", count, tc.stored)
			}
			if _, err := db.Exec(`DROP TRIGGER reject_capture`); err != nil {
				t.Fatal(err)
			}
			response = makeRequest(t, validPayload(t, nil), "")
			if response.Code != http.StatusAccepted || storage.CountTotal() != tc.stored+1 {
				t.Fatal("a valid later request did not recover after the storage failure")
			}
		})
	}
}
