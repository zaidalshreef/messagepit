package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestManagedAICatalogStorageRequiresCurrentAdminAndRejectsStaleWrites(t *testing.T) {
	previousDB, previousTenant, previousLocal, previousOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = previousDB, previousTenant, previousLocal, previousOpen
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "ai-settings.db"), "", true, false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	if err := BootstrapLocalAdmin(ctx, "admin", "synthetic-admin-password"); err != nil {
		t.Fatal(err)
	}
	admin, err := AuthenticateLocalUser(ctx, "admin", "synthetic-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateLocalUser(ctx, "viewer", "synthetic-viewer-password"); err != nil {
		t.Fatal(err)
	}
	viewer, err := AuthenticateLocalUser(ctx, "viewer", "synthetic-viewer-password")
	if err != nil {
		t.Fatal(err)
	}
	if raw, exists, err := LoadManagedAICatalog(ctx); err != nil || exists || raw != "" {
		t.Fatal("a new workspace had managed AI settings")
	}
	initial := `{"providers":[]}`
	if _, err := CompareAndSwapManagedAICatalog(ctx, viewer, "", false, initial); !errors.Is(err, ErrAISettingsAccess) {
		t.Fatal("a non-administrator changed AI settings")
	}
	if _, err := CompareAndSwapManagedAICatalog(ctx, admin, "", false, strings.Repeat("x", 129<<10)); !errors.Is(err, ErrInvalidAISettings) {
		t.Fatal("oversized settings were not rejected")
	}
	if ok, err := CompareAndSwapManagedAICatalog(ctx, admin, "", false, initial); err != nil || !ok {
		t.Fatalf("administrator could not save initial settings: %v", err)
	}
	if ok, err := CompareAndSwapManagedAICatalog(ctx, admin, "", false, initial); err != nil || ok {
		t.Fatal("a stale initial write replaced existing settings")
	}
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for _, next := range []string{`{"providers": []}`, `{"providers":[ ]}`} {
		wg.Add(1)
		go func(value string) {
			defer wg.Done()
			ok, err := CompareAndSwapManagedAICatalog(ctx, admin, initial, true, value)
			if err != nil {
				t.Errorf("concurrent catalog write failed: %v", err)
			}
			results <- ok
		}(next)
	}
	wg.Wait()
	close(results)
	winners := 0
	for ok := range results {
		if ok {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent edits had %d winners", winners)
	}
	current, exists, err := LoadManagedAICatalog(ctx)
	if err != nil || !exists || current == initial {
		t.Fatal("winning settings were not stored")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if ok, err := CompareAndSwapManagedAICatalog(canceled, admin, current, true, initial); err == nil || ok {
		t.Fatal("a canceled write changed settings")
	}
	if err := ResetLocalAdministrator(ctx, "admin", "synthetic-new-admin-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := CompareAndSwapManagedAICatalog(ctx, admin, current, true, initial); !errors.Is(err, ErrAISettingsAccess) {
		t.Fatal("a stale administrator session changed settings")
	}
	config.LocalAuth, config.OpenWorkspace = false, true
	open := websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true}
	if ok, err := CompareAndSwapManagedAICatalog(ctx, open, current, true, initial); err != nil || !ok {
		t.Fatalf("open workspace administrator could not save settings: %v", err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	if raw, exists, err := LoadManagedAICatalog(ctx); err != nil || !exists || raw != initial {
		t.Fatal("managed settings did not survive database reopen")
	}
}
