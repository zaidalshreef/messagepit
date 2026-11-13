package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
)

func TestSMSMediaScopeIntegrityAndCleanup(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "media.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("sms_media")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic media scope")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"Allowed", "Other"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		environments, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatalf("environment: %v", err)
		}
		envs = append(envs, environments[0].ID)
	}
	token, _, err := IssueServiceToken(ctx, envs[0], "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	links := []string{"https://media.example.test/one.png?token=synthetic", "http://127.0.0.1/two.pdf"}
	id, err := StoreServiceSMS(ctx, token, "from", "to", "searchable body", "account", "media-test", true, links...)
	if err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || !reflect.DeepEqual(message.MediaURLs, links) {
		t.Fatalf("media URLs were not retained: %v", err)
	}
	list, err := ListEnvironmentSMS(envs[0], 0, 10)
	if err != nil || len(list) != 1 || list[0].MediaCount != 2 {
		t.Fatalf("media count was not retained in the scoped list: %v", err)
	}
	results, count, err := SearchEnvironmentSMS(envs[0], "searchable", 0, 10)
	if err != nil || count != 1 || len(results) != 1 || results[0].MediaCount != 2 {
		t.Fatalf("media count was not retained in scoped search: %v", err)
	}
	other, err := ListEnvironmentSMS(envs[1], 0, 10)
	if err != nil || len(other) != 0 {
		t.Fatal("another environment listed the media capture")
	}
	if err := DeleteEnvironmentRecord(ctx, "sms", id, envs[1]); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("another environment deleted the capture: %v", err)
	}
	if err := RevokeServiceToken(ctx, envs[0], token.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreServiceSMS(ctx, token, "from", "to", "rejected", "account", "", false, links...); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked credential captured media: %v", err)
	}
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET MediaURLs = ? WHERE ID = ?`, tenant("sms_mailbox")), `["sensitive-invalid-url`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := GetSMS(id); !errors.Is(err, ErrUnreadableCapture) || strings.Contains(err.Error(), "sensitive-invalid-url") {
		t.Fatalf("corrupt media did not return a redacted error: %v", err)
	}
	if items, err := ListEnvironmentSMS(envs[0], 0, 10); !errors.Is(err, ErrUnreadableCapture) || len(items) != 0 {
		t.Fatalf("scoped list returned a corrupt media record: %v", err)
	}
	if err := DeleteEnvironmentRecord(ctx, "sms", id, envs[0]); err != nil {
		t.Fatalf("corrupt capture could not be removed: %v", err)
	}
	list, err = ListEnvironmentSMS(envs[0], 0, 10)
	if err != nil || len(list) != 0 {
		t.Fatalf("media capture was not deleted: %v", err)
	}
}
