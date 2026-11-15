package storage

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

// The two representations need not contain identical text in real messages.
func alternativeSearchMessage(plain, html string) []byte {
	return []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Alternative search\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=alt\r\n\r\n" +
		"--alt\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + plain + "\r\n" +
		"--alt\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<html><body>" + html + "</body></html>\r\n--alt--\r\n")
}

func TestEmailSearchIncludesPlainAndHTMLAlternatives(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Alternative search")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Other project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("other environment: %v", err)
	}
	other := environments[0].ID
	var ids []string
	for i := range 2 {
		raw := alternativeSearchMessage(fmt.Sprintf("plainonly عربي %d", i), fmt.Sprintf("htmlonly %d", i))
		id, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	foreign := alternativeSearchMessage("plainonly عربي", "htmlonly")
	if _, err := StoreInEnvironment(ctx, other, &foreign, nil); err != nil {
		t.Fatal(err)
	}
	control := alternativeSearchMessage("different text", "htmlonly")
	controlID, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &control, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"plainonly", "عربي", "htmlonly plainonly"} {
		results, total, err := SearchEnvironmentMessages(LegacyEnvironmentID, query, "", 0, 0, 10)
		if err != nil || total != 2 || len(results) != 2 {
			t.Errorf("search %q returned %d results of %d: %v", query, len(results), total, err)
		}
	}
	results, total, err := SearchEnvironmentMessages(LegacyEnvironmentID, "htmlonly -plainonly", "", 0, 0, 10)
	if err != nil || total != 1 || len(results) != 1 || results[0].ID != controlID {
		t.Errorf("negative alternative search returned %d results of %d: %v", len(results), total, err)
	}
	first, err := ListEnvironmentCapturePage(ctx, LegacyEnvironmentID, "email", "plainonly", "", "", 1)
	if err != nil || first.Total == nil || *first.Total != 2 || first.NextCursor == "" {
		t.Fatalf("first page: %+v, %v", first, err)
	}
	second, err := ListEnvironmentCapturePage(ctx, LegacyEnvironmentID, "email", "plainonly", "", first.NextCursor, 1)
	if err != nil || second.Total == nil || *second.Total != 2 {
		t.Fatalf("second page: %+v, %v", second, err)
	}
	firstItems, firstOK := first.Messages.([]MessageSummary)
	secondItems, secondOK := second.Messages.([]MessageSummary)
	if !firstOK || !secondOK || len(firstItems) != 1 || len(secondItems) != 1 || firstItems[0].ID == secondItems[0].ID {
		t.Fatal("alternative matches did not paginate as distinct messages")
	}
	// A pre-upgrade index did not include the text alternative.
	if _, err := db.Exec(`UPDATE mailbox SET SearchText = ? WHERE ID = ?`, "alternative search htmlonly", ids[0]); err != nil {
		t.Fatal(err)
	}
	before, count, err := SearchEnvironmentMessages(LegacyEnvironmentID, "plainonly", "", 0, 0, 10)
	if err != nil || count != 1 || len(before) != 1 || before[0].ID == ids[0] {
		t.Fatal("historical search fixture not established")
	}
	storedRaw, err := GetMessageRaw(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	ReindexAll()
	after, count, err := SearchEnvironmentMessages(LegacyEnvironmentID, "plainonly", "", 0, 0, 10)
	if err != nil || count != 2 || len(after) != 2 {
		t.Fatalf("reindex did not add the alternative: %d, %v", count, err)
	}
	storedAgain, err := GetMessageRaw(ids[0])
	if err != nil || !bytes.Equal(storedRaw, storedAgain) {
		t.Fatal("reindex changed the captured MIME")
	}
}

func TestStandaloneEmailSearchIncludesPlainAndHTMLAlternatives(t *testing.T) {
	oldDB, oldTenant, oldMax := config.Database, config.TenantID, config.MaxMessages
	oldOpen, oldLocal := config.OpenWorkspace, config.LocalAuth
	config.Database, config.TenantID, config.MaxMessages = filepath.Join(t.TempDir(), "alternatives.db"), "", 0
	config.OpenWorkspace, config.LocalAuth = false, false
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID, config.MaxMessages = oldDB, oldTenant, oldMax
		config.OpenWorkspace, config.LocalAuth = oldOpen, oldLocal
	})
	raw := alternativeSearchMessage("plainonly عربي", "htmlonly")
	id, err := Store(&raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"plainonly", "عربي", "htmlonly plainonly"} {
		items, total, err := Search(query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != id {
			t.Errorf("standalone search %q returned %d results: %v", query, total, err)
		}
	}
	encodedPlain := base64.StdEncoding.EncodeToString([]byte("decodedtext رسالة"))
	encodedHTML := base64.StdEncoding.EncodeToString([]byte("<p>decodedhtml</p>"))
	encoded := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: Encoded alternatives\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=alt\r\n\r\n" +
		"--alt\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encodedPlain + "\r\n" +
		"--alt\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encodedHTML + "\r\n--alt--\r\n")
	encodedID, err := Store(&encoded, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"decodedtext", "رسالة", "decodedhtml"} {
		items, total, err := Search(query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != encodedID {
			t.Errorf("encoded search %q returned %d results: %v", query, total, err)
		}
	}
}
