package sendgrid

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSendGridAttachmentsPreservedAndScoped(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "attachments.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, other, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic attachments")
				if err != nil {
					t.Fatal(err)
				}
				for index := range 2 {
					project, err := storage.CreateProject(ctx, group.ID, []string{"Allowed", "Other"}[index])
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatalf("environment: %v", err)
					}
					if index == 0 {
						environment = envs[0].ID
					} else {
						other = envs[0].ID
					}
				}
				if mode == "local" {
					_, value, err := storage.IssueServiceToken(ctx, environment, "synthetic", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					secret = value
				}
			}
			file := []byte{0, 1, 2, 3, 254, 255, '\n', 'X'}
			image := []byte{137, 'P', 'N', 'G', 13, 10, 26, 10, 1, 2, 3}
			payload := validPayload(t, map[string]any{
				"content": []map[string]string{{"type": "text/plain", "value": "Plain body"}, {"type": "text/html", "value": `<p>HTML body <img src="cid:logo-1"></p>`}},
				"attachments": []map[string]string{
					{"content": base64.StdEncoding.EncodeToString(file), "filename": "تقرير QA.bin", "type": "application/octet-stream"},
					{"content": base64.StdEncoding.EncodeToString(image), "filename": "logo.png", "type": "image/png", "disposition": "inline", "content_id": "logo-1"},
				},
			})
			r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(payload))
			r.RemoteAddr = "127.0.0.1:1234"
			if mode == "open" {
				r.Header.Set("X-DevLab-Environment", environment)
			}
			if secret != "" {
				r.Header.Set("Authorization", "Bearer "+secret)
			}
			w := httptest.NewRecorder()
			CreateMessage(w, r)
			if w.Code != http.StatusAccepted {
				t.Fatalf("capture returned %d: %s", w.Code, w.Body.String())
			}
			var ids []string
			if mode == "standalone" {
				for _, m := range listMessages(t) {
					ids = append(ids, m.ID)
				}
			} else {
				messages, err := storage.ListEnvironmentMessages(environment, 0, 0, 100)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range messages {
					ids = append(ids, m.ID)
				}
				hidden, err := storage.ListEnvironmentMessages(other, 0, 0, 100)
				if err != nil || len(hidden) != 0 {
					t.Fatalf("other environment received a capture: %v", err)
				}
			}
			if len(ids) != 1 {
				t.Fatalf("got %d captures, want 1", len(ids))
			}
			message, err := storage.ReadMessage(ids[0])
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(message.Text, "Plain body") || !strings.Contains(message.HTML, `cid:logo-1`) {
				t.Fatal("message bodies were not preserved")
			}
			if len(message.Attachments) != 1 || len(message.Inline) != 1 {
				t.Fatalf("got %d files and %d inline parts", len(message.Attachments), len(message.Inline))
			}
			if message.Attachments[0].FileName != "تقرير QA.bin" || message.Inline[0].FileName != "logo.png" || message.Inline[0].ContentID != "logo-1" {
				t.Fatal("attachment metadata was not preserved")
			}
			for _, item := range []struct {
				id   string
				want []byte
			}{{message.Attachments[0].PartID, file}, {message.Inline[0].PartID, image}} {
				part, err := storage.GetAttachmentPart(ids[0], item.id)
				if err != nil || !bytes.Equal(part.Content, item.want) {
					t.Fatalf("attachment bytes differ: %v", err)
				}
			}
		})
	}
}

func TestSendGridRejectsInvalidAttachmentsWithoutCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "invalid-attachments.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			var secret string
			if mode == "local" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic invalid attachments")
				if err != nil {
					t.Fatal(err)
				}
				project, err := storage.CreateProject(ctx, group.ID, "Allowed")
				if err != nil {
					t.Fatal(err)
				}
				envs, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(envs) != 1 {
					t.Fatalf("environment: %v", err)
				}
				_, secret, err = storage.IssueServiceToken(ctx, envs[0].ID, "synthetic", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
			}
			valid := map[string]string{"content": "dGVzdA==", "filename": "valid.txt", "type": "text/plain"}
			cases := map[string]map[string]string{
				"missing content":         {"filename": "test.txt"},
				"bad base64":              {"filename": "test.txt", "content": "not-base64!"},
				"missing filename":        {"content": "dGVzdA=="},
				"injected filename":       {"filename": "test\r\nBcc: hidden@example.test", "content": "dGVzdA=="},
				"control in filename":     {"filename": "test\x00.txt", "content": "dGVzdA=="},
				"injected media type":     {"filename": "test.txt", "content": "dGVzdA==", "type": "text/plain\r\nBcc: hidden@example.test"},
				"empty media type":        {"filename": "test.txt", "content": "dGVzdA==", "type": ""},
				"media type parameters":   {"filename": "test.txt", "content": "dGVzdA==", "type": "text/plain; charset=utf-8"},
				"bad disposition":         {"filename": "test.txt", "content": "dGVzdA==", "disposition": "unknown"},
				"empty disposition":       {"filename": "test.txt", "content": "dGVzdA==", "disposition": ""},
				"injected content id":     {"filename": "test.txt", "content": "dGVzdA==", "content_id": "logo\r\nBcc: hidden@example.test"},
				"invalid content id":      {"filename": "test.txt", "content": "dGVzdA==", "content_id": "<logo>"},
				"conflicting content ids": {"filename": "test.txt", "content": "dGVzdA==", "content_id": "one", "contentId": "two"},
			}
			for name, invalid := range cases {
				t.Run(name, func(t *testing.T) {
					r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(validPayload(t, map[string]any{"attachments": []map[string]string{valid, invalid}})))
					r.RemoteAddr = "127.0.0.1:1234"
					if secret != "" {
						r.Header.Set("Authorization", "Bearer "+secret)
					}
					response := httptest.NewRecorder()
					CreateMessage(response, r)
					if response.Code != http.StatusBadRequest {
						t.Fatalf("invalid attachment returned %d, want 400", response.Code)
					}
					assertJSONError(t, response)
				})
			}
			if count := storage.CountTotal(); count != 0 {
				t.Fatalf("invalid requests stored %d messages", count)
			}
		})
	}
}

func TestSendGridAcceptsSDKInlineContentID(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "sdk-content-id.db"), "", false, false, 0
	setup()
	defer storage.Close()
	response := makeRequest(t, validPayload(t, map[string]any{
		"attachments": []map[string]string{{"filename": "logo.png", "content": "dGVzdA==", "disposition": "inline", "contentId": "sdk-logo"}},
	}), "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("SDK-shaped input returned %d", response.Code)
	}
	messages := listMessages(t)
	if len(messages) != 1 {
		t.Fatalf("got %d messages", len(messages))
	}
	message, err := storage.ReadMessage(messages[0].ID)
	if err != nil || len(message.Inline) != 1 || message.Inline[0].ContentID != "sdk-logo" {
		t.Fatalf("SDK inline content ID was not retained: %v", err)
	}
}

func TestSendGridAttachmentDefaultsAndPartLimit(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "attachment-limits.db"), "", false, mode == "open", 0
			setup()
			defer storage.Close()
			parts := make([]map[string]string, 1000)
			for i := range parts {
				parts[i] = map[string]string{"content": "dGVzdA==", "filename": "sample.bin"}
			}
			response := makeRequest(t, validPayload(t, map[string]any{"attachments": parts}), "")
			if response.Code != http.StatusBadRequest || storage.CountTotal() != 0 {
				t.Fatalf("excess MIME parts returned %d or stored a capture", response.Code)
			}
			response = makeRequest(t, validPayload(t, map[string]any{"attachments": parts[:999]}), "")
			if response.Code != http.StatusAccepted || storage.CountTotal() != 1 {
				t.Fatalf("attachments at the MIME limit returned %d", response.Code)
			}
			messages := listMessages(t)
			message, err := storage.ReadMessage(messages[0].ID)
			if err != nil || len(message.Attachments) != 999 {
				t.Fatalf("attachments at the limit were not available: %v", err)
			}
			if message.Attachments[0].ContentType != "application/octet-stream" {
				t.Fatalf("default attachment type was %q", message.Attachments[0].ContentType)
			}
		})
	}
}

func TestSendGridAttachmentExpandedBatchIsAtomic(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "attachment-batch.db"), "", false, true, 0
	setup()
	defer storage.Close()
	large := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'x'}, 6<<20))
	payload := validPayload(t, map[string]any{
		"personalizations": []map[string]any{{"to": []map[string]string{{"email": "one@example.test"}, {"email": "two@example.test"}, {"email": "three@example.test"}, {"email": "four@example.test"}}}},
		"attachments":      []map[string]string{{"filename": "large.bin", "content": large}},
	})
	response := makeRequest(t, payload, "")
	if response.Code != http.StatusRequestEntityTooLarge || storage.CountTotal() != 0 {
		t.Fatalf("expanded batch returned %d or stored a partial capture", response.Code)
	}
}
