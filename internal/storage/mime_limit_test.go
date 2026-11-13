package storage

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/jhillyerd/enmime/v2"
)

func emailWithParts(count int) []byte {
	var b strings.Builder
	b.WriteString("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: synthetic multipart\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=B\r\n\r\n")
	for i := 0; i < count; i++ {
		b.WriteString("--B\r\nContent-Type: text/plain\r\n\r\nsynthetic\r\n")
	}
	b.WriteString("--B--\r\n")
	return []byte(b.String())
}

func TestEmailCaptureRejectsExcessMIMEParts(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	for _, mode := range []string{"workspace", "workspace batch"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "mime-limit.db"))
			config.LocalAuth, config.OpenWorkspace = false, true
			setup("mime_limit")
			defer Close()
			ctx := context.Background()
			group, err := CreateGroup(ctx, "Synthetic group")
			if err != nil {
				t.Fatal(err)
			}
			project, err := CreateProject(ctx, group.ID, "Synthetic project")
			if err != nil {
				t.Fatal(err)
			}
			environments, err := ListProjectEnvironments(ctx, project.ID)
			if err != nil || len(environments) != 1 {
				t.Fatalf("environment: %v", err)
			}
			environment := environments[0].ID

			tooMany, normal := emailWithParts(1001), emailWithParts(2)
			switch mode {
			case "workspace":
				_, err = StoreInEnvironment(ctx, environment, &tooMany, nil)
			case "workspace batch":
				_, err = StoreEmailBatchInEnvironment(ctx, environment, [][]byte{normal, tooMany}, nil)
			}
			var limit *enmime.TooManyPartsError
			if !errors.As(err, &limit) || limit.Limit != 1000 {
				t.Fatalf("excess MIME parts did not return the limit error: %v", err)
			}
			for _, table := range []string{"mailbox", "mailbox_data", "message_ownership"} {
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant(table)).Scan(&count); err != nil || count != 0 {
					t.Fatalf("rejected message left %d rows in %s: %v", count, table, err)
				}
			}
			id, err := StoreInEnvironment(ctx, environment, &normal, nil)
			if err != nil || id == "" {
				t.Fatalf("normal message after rejection: %v", err)
			}
			raw, err := GetMessageRaw(id)
			if err != nil || !bytes.Equal(raw, normal) {
				t.Fatalf("normal message was not preserved: %v", err)
			}
		})
	}
}

// This also runs against the explicitly configured isolated rqlite fixture.
func TestStandaloneEmailMIMEPartLimit(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("mime_limit_standalone")
	defer Close()
	tooMany, normal := emailWithParts(1001), emailWithParts(2)
	_, err := Store(&tooMany, nil)
	var limit *enmime.TooManyPartsError
	if !errors.As(err, &limit) || limit.Limit != 1000 {
		t.Fatalf("excess MIME parts did not return the limit error: %v", err)
	}
	for _, table := range []string{"mailbox", "mailbox_data"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant(table)).Scan(&count); err != nil || count != 0 {
			t.Fatalf("rejected message left %d rows in %s: %v", count, table, err)
		}
	}
	id, err := Store(&normal, nil)
	if err != nil || id == "" {
		t.Fatalf("normal message after rejection: %v", err)
	}
	raw, err := GetMessageRaw(id)
	if err != nil || !bytes.Equal(raw, normal) {
		t.Fatalf("normal message was not preserved: %v", err)
	}
}
