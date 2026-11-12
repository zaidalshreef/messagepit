package storage

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestEncodedAttachmentNamesAreInspectableSearchableAndDownloadable(t *testing.T) {
	oldDB, oldTenant, oldMax := config.Database, config.TenantID, config.MaxMessages
	config.Database, config.TenantID, config.MaxMessages = filepath.Join(t.TempDir(), "attachments.db"), "", 0
	t.Cleanup(func() { config.Database, config.TenantID, config.MaxMessages = oldDB, oldTenant, oldMax })
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Attachment fixtures")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Attachment fixtures")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	environmentID := environments[0].ID
	var olderMessage string
	cases := []struct {
		name, contentType, disposition, filename string
	}{
		{"latin1", "application/octet-stream", `attachment; filename*=iso-8859-1''caf%E9.txt`, "café.txt"},
		{"utf8 control", "application/octet-stream", `attachment; filename*=utf-8''r%C3%A9sum%C3%A9.txt`, "résumé.txt"},
		{"windows charset", "application/octet-stream", `attachment; filename*=windows-1252''%80uro.txt`, "€uro.txt"},
		{"continuation", "application/octet-stream", `attachment; filename*0*=iso-8859-1''Cl%E9; filename*1*=a%2Etxt`, "Cléa.txt"},
		{"plain continuation", "application/octet-stream", `attachment; filename*0*=iso-8859-1''Cr%E8; filename*1=me.txt`, "Crème.txt"},
		{"extended overrides fallback", "application/octet-stream", `attachment; filename="fallback.txt"; filename*=iso-8859-1''ma%F1ana.txt`, "mañana.txt"},
		{"content type name", `application/octet-stream; name*=iso-8859-1''ol%E9.txt`, "attachment", "olé.txt"},
		{"plain control", "application/octet-stream", `attachment; filename="plain.txt"`, "plain.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic attachment\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nhello\r\n--B\r\nContent-Type: " + tc.contentType + "\r\nContent-Disposition: " + tc.disposition + "\r\nContent-Transfer-Encoding: base64\r\n\r\nSGVsbG8=\r\n--B--\r\n")
			id, err := StoreInEnvironment(ctx, environmentID, &body, nil)
			if err != nil || id == "" {
				t.Fatalf("store: id=%q err=%v", id, err)
			}
			if tc.name == "latin1" {
				olderMessage = id
			}
			message, err := ReadMessage(id)
			if err != nil {
				t.Fatal(err)
			}
			if len(message.Attachments) != 1 || message.Attachments[0].FileName != tc.filename {
				t.Fatalf("attachments = %+v; want %q", message.Attachments, tc.filename)
			}
			part, err := GetAttachmentPart(id, message.Attachments[0].PartID)
			if err != nil || !bytes.Equal(part.Content, []byte("Hello")) {
				t.Fatalf("attachment content unavailable: %v", err)
			}
			raw, err := GetMessageRaw(id)
			if err != nil || !bytes.Equal(raw, body) {
				t.Fatalf("raw email changed: %v", err)
			}
			matches, _, err := SearchEnvironmentMessages(environmentID, strings.ToLower(tc.filename), "", 0, 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, match := range matches {
				found = found || match.ID == id
			}
			if !found {
				t.Fatalf("search did not find filename %q", tc.filename)
			}
		})
	}
	// A message indexed by the previous parser needs a reindex for filename search.
	if olderMessage == "" {
		t.Fatal("missing older-message fixture")
	}
	if _, err := db.ExecContext(ctx, "UPDATE "+tenant("mailbox")+" SET SearchText = ? WHERE ID = ?", "synthetic attachment", olderMessage); err != nil {
		t.Fatal(err)
	}
	before, _, err := SearchEnvironmentMessages(environmentID, "café.txt", "", 0, 0, 50)
	if err != nil || len(before) != 0 {
		t.Fatalf("older index fixture was not established: %v", err)
	}
	ReindexAll()
	after, _, err := SearchEnvironmentMessages(environmentID, "café.txt", "", 0, 0, 50)
	if err != nil || len(after) != 1 || after[0].ID != olderMessage {
		t.Fatalf("reindex did not restore the attachment filename search: %v", err)
	}
}
