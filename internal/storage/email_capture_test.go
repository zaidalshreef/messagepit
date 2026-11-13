package storage

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
)

func TestEmailCaptureWrappersRejectInvalidScopeBeforeReadingBody(t *testing.T) {
	if _, err := StoreInEnvironment(context.Background(), "", nil, nil); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("missing environment returned %v", err)
	}
	if _, err := StoreServiceEmail(context.Background(), ServiceToken{}, nil, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("missing service token returned %v", err)
	}
}

func TestBlindRecipientMetadataFailureDoesNotEraseCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "blind-metadata.db"))
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("blind_metadata")
	defer Close()
	capture := EmailCapture{
		Body:            []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody"),
		BlindCopies:     []mail.Address{{Address: "blind@example.test", Name: "Synthetic"}},
		CaptureMetadata: map[string]string{"scenario": "preserve"},
	}
	id, err := StoreStandaloneEmailCapture(capture, nil)
	if err != nil {
		t.Fatal(err)
	}
	var original string
	if err := db.QueryRow(fmt.Sprintf(`SELECT Metadata FROM %s WHERE ID = ?`, tenant("mailbox")), id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	const damaged = `["sensitive-synthetic-value"]`
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Metadata = ? WHERE ID = ?`, tenant("mailbox")), damaged, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMessage(id); !errors.Is(err, ErrUnreadableCapture) || strings.Contains(err.Error(), "sensitive-synthetic-value") {
		t.Fatalf("corrupt metadata returned an incomplete message or exposed data: %v", err)
	}
	ReindexAll()
	var after string
	if err := db.QueryRow(fmt.Sprintf(`SELECT Metadata FROM %s WHERE ID = ?`, tenant("mailbox")), id).Scan(&after); err != nil || after != damaged {
		t.Fatalf("reindex overwrote unreadable metadata: %v", err)
	}
	oversized := `{"CaptureMetadata":{"synthetic":"` + strings.Repeat("x", MaxCaptureMetadataBytes) + `"}}`
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Metadata = ? WHERE ID = ?`, tenant("mailbox")), oversized, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMessage(id); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatalf("oversized stored metadata was exposed: %v", err)
	}
	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Metadata = ? WHERE ID = ?`, tenant("mailbox")), original, id); err != nil {
		t.Fatal(err)
	}
	ReindexAll()
	message, err := ReadMessage(id)
	if err != nil || len(message.Bcc) != 1 || message.Bcc[0].Address != "blind@example.test" || message.CaptureMetadata["scenario"] != "preserve" {
		t.Fatalf("blind recipient did not recover after repair: %v", err)
	}
}

func TestBlindRecipientBatchLimitPreventsPartialCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "blind-budget.db"))
	config.LocalAuth, config.OpenWorkspace = false, true
	setup("blind_budget")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic budget")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	capture := EmailCapture{
		Body:        []byte("From: sender@example.test\r\nTo: recipient@example.test\r\n\r\nSynthetic"),
		BlindCopies: []mail.Address{{Address: "blind@example.test", Name: strings.Repeat("x", 6<<20)}},
	}
	if _, err := StoreEmailCapturesInEnvironment(ctx, envs[0].ID, []EmailCapture{capture, capture, capture}, nil); !errors.Is(err, ErrEmailBatchTooLarge) {
		t.Fatalf("expanded blind-recipient batch was not rejected: %v", err)
	}
	if messages, err := ListEnvironmentMessages(envs[0].ID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatalf("oversized batch left partial captures: %v", err)
	}
	capture.BlindCopies[0].Name = "Synthetic"
	if ids, err := StoreEmailCapturesInEnvironment(ctx, envs[0].ID, []EmailCapture{capture}, nil); err != nil || len(ids) != 1 {
		t.Fatalf("normal retry after oversized batch failed: %v", err)
	}
	bad := capture
	bad.CaptureMetadata = map[string]string{"synthetic": strings.Repeat("x", MaxCaptureMetadataBytes)}
	if _, err := StoreEmailCapturesInEnvironment(ctx, envs[0].ID, []EmailCapture{capture, bad}, nil); err == nil {
		t.Fatal("oversized capture metadata was accepted")
	}
	if messages, err := ListEnvironmentMessages(envs[0].ID, 0, 0, 10); err != nil || len(messages) != 1 {
		t.Fatalf("invalid metadata left a partial batch: %v", err)
	}
}

func TestBlindRecipientBatchRollsBackCredentialRevocation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "blind-token.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("blind_token")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic token check")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("environment: %v", err)
	}
	token, _, err := IssueServiceToken(ctx, envs[0].ID, "synthetic", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_blind_token AFTER INSERT ON %s WHEN instr(NEW.Metadata, 'blind-two@example.test') > 0 BEGIN UPDATE %s SET Revoked = 1; END`, tenant("mailbox"), tenant("service_tokens"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	captures := []EmailCapture{
		{Body: []byte("From: a@example.test\r\nTo: first@example.test\r\n\r\nSynthetic"), BlindCopies: []mail.Address{{Address: "blind-one@example.test"}}, CaptureMetadata: map[string]string{"scenario": "first"}},
		{Body: []byte("From: a@example.test\r\nTo: second@example.test\r\n\r\nSynthetic"), BlindCopies: []mail.Address{{Address: "blind-two@example.test"}}, CaptureMetadata: map[string]string{"scenario": "second"}},
	}
	if ids, err := StoreServiceEmailCaptures(ctx, token, captures, nil); len(ids) != 0 || !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("batch accepted a revoked credential: %v", err)
	}
	if messages, err := ListEnvironmentMessages(envs[0].ID, 0, 0, 10); err != nil || len(messages) != 0 {
		t.Fatalf("revoked batch left partial captures: %v", err)
	}
	if _, err := ActiveServiceToken(ctx, token.ID); err != nil {
		t.Fatalf("transaction did not roll back token mutation: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_blind_token`); err != nil {
		t.Fatal(err)
	}
	ids, err := StoreServiceEmailCaptures(ctx, token, captures, nil)
	if err != nil || len(ids) != 2 {
		t.Fatalf("valid retry failed: %v", err)
	}
	for i, id := range ids {
		message, err := ReadMessage(id)
		if err != nil || len(message.Bcc) != 1 || message.Bcc[0].Address != captures[i].BlindCopies[0].Address || message.CaptureMetadata["scenario"] != captures[i].CaptureMetadata["scenario"] {
			t.Fatalf("retry lost blind recipient: %v", err)
		}
	}
}
