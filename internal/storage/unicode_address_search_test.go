package storage

import (
	"context"
	"fmt"
	"mime"
	"path/filepath"
	"testing"
)

func TestScopedUnicodeAddressFiltersPreserveInputCase(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "unicode-addresses.db"))
	setup("unicode_address_search")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Unicode address filters")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Search")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("default environment unavailable")
	}
	environment := envs[0].ID
	other, err := CreateProjectEnvironment(ctx, project.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	encode := func(value string) string { return mime.QEncoding.Encode("utf-8", value) }
	message := []byte(fmt.Sprintf("From: %s <sender@example.test>\r\nTo: %s <to@example.test>, %s <arabic@example.test>\r\nCc: %s <cc@example.test>\r\nBcc: %s <bcc@example.test>\r\nReply-To: %s <reply@example.test>\r\nSubject: Synthetic\r\n\r\nBody", encode("Élodie"), encode("Ömer"), encode("مها"), encode("Ñora"), encode("Ümit"), encode("Åsa")))
	id, err := StoreInEnvironment(ctx, environment, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StoreInEnvironment(ctx, other.ID, &message, nil); err != nil {
		t.Fatal(err)
	}
	controlMessage := []byte("From: Other <other@example.test>\r\nTo: target@example.test\r\nSubject: Control\r\n\r\nBody")
	control, err := StoreInEnvironment(ctx, environment, &controlMessage, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"from:Élodie", "from:ÉLODIE", "to:Ömer", "to:مها", "cc:Ñora", "bcc:Ümit", "reply-to:Åsa", "addressed:Élodie", "from:SENDER@EXAMPLE.TEST"} {
		items, total, err := SearchEnvironmentMessages(environment, query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != id {
			t.Errorf("query %q: total=%d items=%d err=%v", query, total, len(items), err)
		}
	}
	for _, query := range []string{"from:élodie", "to:ömer", "cc:ñora", "bcc:ümit", "reply-to:åsa"} {
		items, total, err := SearchEnvironmentMessages(environment, query, "", 0, 0, 10)
		if err != nil || total != 0 || len(items) != 0 {
			t.Errorf("query %q unexpectedly matched: total=%d err=%v", query, total, err)
		}
	}
	items, total, err := SearchEnvironmentMessages(environment, "-from:Élodie", "", 0, 0, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != control {
		t.Fatal("negative Unicode address filter returned the wrong captures")
	}
}
