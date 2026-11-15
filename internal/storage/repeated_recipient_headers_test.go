package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"net/mail"
	"slices"
	"testing"
)

func TestRepeatedRecipientHeadersInspection(t *testing.T) {
	emailCallbackWorkspace(t)
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Repeated recipient headers")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Other environment")
	if err != nil {
		t.Fatal(err)
	}
	other, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(other) != 1 {
		t.Fatal("other test environment not created")
	}
	raw := []byte("From: sender@example.test\r\n" +
		"To: first@example.test\r\nTo: \"Quote@tag\"@example.test, second@example.test\r\n" +
		"Cc: copy1@example.test\r\nCc: =?UTF-8?Q?Support=2C_Team?= <copy2@example.test>\r\n" +
		"Bcc: blind1@example.test\r\nBcc: blind2@example.test\r\n" +
		"Subject: Repeated fields\r\n\r\nSynthetic body")
	id, err := StoreInEnvironment(ctx, LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatalf("store capture: %v", err)
	}
	storedRaw, err := GetMessageRaw(id)
	if err != nil || !bytes.Equal(storedRaw, raw) {
		t.Fatal("raw MIME changed")
	}
	message, err := ReadMessage(id)
	if err != nil {
		t.Fatal(err)
	}
	addresses := func(values []*mail.Address) []string {
		var result []string
		for _, value := range values {
			result = append(result, value.Address)
		}
		return result
	}
	for _, field := range []struct {
		name string
		got  []*mail.Address
		want []string
	}{
		{"To", message.To, []string{"first@example.test", "Quote@tag@example.test", "second@example.test"}},
		{"Cc", message.Cc, []string{"copy1@example.test", "copy2@example.test"}},
		{"Bcc", message.Bcc, []string{"blind1@example.test", "blind2@example.test"}},
	} {
		if got := addresses(field.got); !slices.Equal(got, field.want) {
			t.Errorf("inspected %s = %q; want %q", field.name, got, field.want)
		}
	}
	if len(message.Cc) != 2 || message.Cc[1].Name != "Support, Team" {
		t.Error("encoded display name in the second field was not preserved")
	}
	for _, query := range []string{"second@example.test", "to:second@example.test", "cc:copy2@example.test", "bcc:blind2@example.test"} {
		items, total, err := SearchEnvironmentMessages(LegacyEnvironmentID, query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != id {
			t.Errorf("search %q returned %d results (total %d): %v", query, len(items), total, err)
		}
		_, otherTotal, err := SearchEnvironmentMessages(other[0].ID, query, "", 0, 0, 10)
		if err != nil || otherTotal != 0 {
			t.Errorf("search %q crossed environments: total %d, error %v", query, otherTotal, err)
		}
	}
	rows, err := db.Query(`SELECT Recipient FROM email_callback_jobs WHERE RecordID = ? ORDER BY Recipient`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var recipients []string
	for rows.Next() {
		var recipient string
		if err := rows.Scan(&recipient); err != nil {
			t.Fatal(err)
		}
		recipients = append(recipients, recipient)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"\"Quote@tag\"@example.test", "blind1@example.test", "blind2@example.test", "copy1@example.test", "copy2@example.test", "first@example.test", "second@example.test"}
	if !slices.Equal(recipients, want) {
		t.Errorf("local callback recipients = %q; want %q", recipients, want)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulate the old first-field-only index, then use the existing reindexer.
	metadata, err := GetMetadata(id)
	if err != nil || len(metadata.To) < 2 || len(metadata.Cc) < 2 || len(metadata.Bcc) < 2 {
		t.Fatal("capture metadata does not contain all repeated fields")
	}
	metadata.To, metadata.Cc, metadata.Bcc = metadata.To[:1], metadata.Cc[:1], metadata.Bcc[:1]
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE mailbox SET Metadata = ?, SearchText = ? WHERE ID = ?`, string(encoded), "old index", id); err != nil {
		t.Fatal(err)
	}
	ReindexAll()
	for _, query := range []string{"to:second@example.test", "copy2@example.test", "bcc:blind2@example.test"} {
		items, total, err := SearchEnvironmentMessages(LegacyEnvironmentID, query, "", 0, 0, 10)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != id {
			t.Errorf("reindexed search %q returned %d results (total %d): %v", query, len(items), total, err)
		}
	}
}
