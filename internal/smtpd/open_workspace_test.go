package smtpd

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestOpenWorkspaceSMTPRequiresNoCredential(t *testing.T) {
	oldOpen, oldLocal, oldEnvironment, oldDB := config.OpenWorkspace, config.LocalAuth, config.OpenCaptureEnvironment, config.Database
	config.OpenWorkspace, config.LocalAuth, config.OpenCaptureEnvironment = true, false, ""
	config.Database = filepath.Join(t.TempDir(), "open-smtp.db")
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth, config.OpenCaptureEnvironment, config.Database = oldOpen, oldLocal, oldEnvironment, oldDB
	})
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Open SMTP")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environments: %v", err)
	}
	config.OpenCaptureEnvironment = envs[0].ID
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: open SMTP\r\n\r\nSynthetic")
	if _, err := mailHandler(&net.TCPAddr{}, "a@example.test", []string{"b@example.test"}, message, nil); err != nil {
		t.Fatalf("credential-free SMTP capture failed: %v", err)
	}
	items, err := storage.ListEnvironmentMessages(envs[0].ID, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("capture did not reach selected environment: %v", err)
	}
	config.OpenCaptureEnvironment = "missing"
	if _, err := mailHandler(&net.TCPAddr{}, "a@example.test", []string{"b@example.test"}, message, nil); err == nil {
		t.Fatal("capture succeeded with an unknown environment")
	}
}
