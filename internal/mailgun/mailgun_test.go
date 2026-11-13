package mailgun

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

type testField struct {
	name, filename, contentType string
	data                        []byte
}

func textField(name, value string) testField { return testField{name: name, data: []byte(value)} }

func testMultipart(t *testing.T, fields []testField) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		header := make(textproto.MIMEHeader)
		params := map[string]string{"name": field.name}
		if field.filename != "" {
			params["filename"] = field.filename
		}
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", params))
		if field.contentType != "" {
			header.Set("Content-Type", field.contentType)
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(field.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}

func TestMailgunMessageCaptureAndIsolation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldInsecure, oldLogging := config.SendGridAPIKey, config.AllowInsecureHTTP, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, config.AllowInsecureHTTP, logger.NoLogging = oldKey, oldInsecure, oldLogging
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "mailgun.db"), "", mode == "local", mode == "open", 0
			config.SendGridAPIKey, config.AllowInsecureHTTP, logger.NoLogging = "", false, true
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-listener-key"
			}
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var environment, other, writer, viewer, revoked string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic Mailgun")
				if err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 2; i++ {
					project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", i))
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatal("project environment was not created")
					}
					if i == 0 {
						environment = envs[0].ID
					} else {
						other = envs[0].ID
					}
				}
			}
			if mode == "local" {
				_, writer, _ = storage.IssueServiceToken(ctx, environment, "writer", access.Developer, time.Hour)
				_, viewer, _ = storage.IssueServiceToken(ctx, environment, "viewer", access.Viewer, time.Hour)
				token, secret, err := storage.IssueServiceToken(ctx, environment, "revoked", access.Developer, time.Hour)
				if err != nil || writer == "" || viewer == "" || storage.RevokeServiceToken(ctx, environment, token.ID) != nil {
					t.Fatal("could not prepare service credentials")
				}
				revoked = secret
			} else if mode == "standalone" {
				writer = config.SendGridAPIKey
			}
			fields := []testField{
				textField("from", "QA Sender <sender@example.test>"),
				textField("to", `"QA, One" <one@example.test>, two@example.test`),
				textField("cc", "copy@example.test"), textField("bcc", "blind@example.test"),
				textField("h:Reply-To", "reply@example.test"), textField("subject", "اختبار Mailgun"),
				textField("text", "Synthetic text\nمرحبا"), textField("html", `<p>Synthetic <img src="cid:logo-1"></p>`),
				{name: "attachment", filename: "report.bin", contentType: "application/octet-stream", data: []byte{0, 1, 2, 254, 255}},
				{name: "inline", filename: "logo-1", contentType: "image/png", data: []byte{137, 80, 78, 71, 13, 10, 26, 10, 1}},
			}
			request := func(items []testField, secret, env, correlation, remote string, duplicate, secure bool) *httptest.ResponseRecorder {
				t.Helper()
				body, contentType := testMultipart(t, items)
				r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
				r = mux.SetURLVars(r, map[string]string{"domain": "example.test"})
				r.RemoteAddr = remote
				r.Header.Set("Content-Type", contentType)
				if secret != "" {
					r.SetBasicAuth("api", secret)
				}
				if duplicate {
					r.Header.Add("Authorization", "Basic c3ludGhldGljOnN5bnRoZXRpYw==")
				}
				if env != "" {
					r.Header.Set("X-DevLab-Environment", env)
				}
				if correlation != "" {
					r.Header.Set(storage.CorrelationHeader, correlation)
				}
				if secure {
					r.TLS = &tls.ConnectionState{}
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				if strings.Contains(w.Body.String(), writer) && writer != "" || strings.Contains(w.Body.String(), "Synthetic text") {
					t.Fatal("response exposed message content or credentials")
				}
				return w
			}
			if mode != "open" {
				for _, secret := range []string{"", "wrong", viewer, revoked} {
					if w := request(fields, secret, environment, "", "127.0.0.1:1234", false, false); w.Code != http.StatusUnauthorized {
						t.Errorf("invalid credential returned %d", w.Code)
					}
				}
				if w := request(fields, writer, environment, "", "127.0.0.1:1234", true, false); w.Code != http.StatusUnauthorized {
					t.Errorf("duplicate credentials returned %d", w.Code)
				}
			}
			if mode == "local" {
				if w := request(fields, writer, environment, "", "192.0.2.4:1234", false, false); w.Code != http.StatusUnauthorized {
					t.Errorf("remote plaintext credential returned %d", w.Code)
				}
				if w := request(nil, writer, environment, "", "192.0.2.4:1234", false, true); w.Code != http.StatusBadRequest {
					t.Errorf("TLS request did not reach validation: %d", w.Code)
				}
			}
			list := func(env string) []storage.MessageSummary {
				t.Helper()
				var items []storage.MessageSummary
				var err error
				if mode == "standalone" {
					items, err = storage.List(0, 0, 20)
				} else {
					items, err = storage.ListEnvironmentMessages(env, 0, 0, 20)
				}
				if err != nil {
					t.Fatal(err)
				}
				return items
			}
			badCases := [][]testField{
				nil,
				append(append([]testField{}, fields...), textField("template", "synthetic-template")),
				append(append([]testField{}, fields...), textField("recipient-variables", `{}`)),
				append(append([]testField{}, fields...), textField("o:deliverytime", "tomorrow")),
				append(append([]testField{}, fields...), textField("subject", "duplicate")),
				append(append([]testField{}, fields...), textField("to", "not-an-email")),
				append(append([]testField{}, fields...), textField("h:Bcc", "hidden@example.test")),
				{textField("from", "sender@example.test"), textField("to", "first@example.test"), textField("subject", "injected\r\nBcc: hidden@example.test"), textField("text", "Hello")},
				{textField("from", "sender@example.test"), textField("to", "first@example.test"), textField("subject", "Synthetic"), textField("text", "")},
				{textField("from", "sender@example.test"), textField("to", "first@example.test"), textField("subject", "Synthetic"), {name: "text", data: []byte{0xff}}},
				append(append([]testField{}, fields...), testField{name: "attachment", data: []byte("missing filename")}),
				append(append([]testField{}, fields...), testField{name: "inline", filename: "bad content id", data: []byte("synthetic")}),
			}
			for _, invalid := range badCases {
				if w := request(invalid, writer, environment, "", "127.0.0.1:1234", false, false); w.Code != http.StatusBadRequest {
					t.Errorf("invalid or unsupported request returned %d", w.Code)
				}
			}
			if mode != "standalone" {
				if w := request(fields, writer, environment, "bad correlation", "127.0.0.1:1234", false, false); w.Code != http.StatusBadRequest {
					t.Errorf("invalid correlation returned %d", w.Code)
				}
			}
			if items := list(environment); len(items) != 0 {
				t.Fatalf("invalid requests stored %d captures", len(items))
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_mailgun_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request(fields, writer, environment, "run-mailgun", "127.0.0.1:1234", false, false); w.Code != http.StatusInternalServerError {
				t.Fatalf("injected storage failure returned %d", w.Code)
			}
			if len(list(environment)) != 0 {
				t.Fatal("failed capture created a message")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_mailgun_capture`); err != nil {
				t.Fatal(err)
			}
			w := request(fields, writer, environment, "run-mailgun", "127.0.0.1:1234", false, false)
			var response struct{ ID, Message string }
			if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ID == "" || response.Message == "" {
				t.Fatalf("valid request returned %d", w.Code)
			}
			items := list(environment)
			if len(items) != 1 {
				t.Fatalf("got %d captures, want one", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Subject != "اختبار Mailgun" || message.From.Address != "sender@example.test" || len(message.To) != 2 || len(message.Cc) != 1 || len(message.Bcc) != 1 || len(message.ReplyTo) != 1 {
				t.Fatal("message address metadata was not preserved")
			}
			if message.MessageID != strings.Trim(response.ID, "<>") || !strings.Contains(message.Text, "Synthetic text\nمرحبا") || !strings.Contains(message.HTML, "cid:logo-1") {
				t.Fatal("message ID or bodies were not preserved")
			}
			if len(message.Attachments) != 1 || len(message.Inline) != 1 || message.Inline[0].ContentID != "logo-1" {
				t.Fatal("attachment or inline metadata was not preserved")
			}
			for _, part := range []struct {
				id   string
				want []byte
			}{{message.Attachments[0].PartID, fields[8].data}, {message.Inline[0].PartID, fields[9].data}} {
				stored, err := storage.GetAttachmentPart(items[0].ID, part.id)
				if err != nil || !bytes.Equal(stored.Content, part.want) {
					t.Fatal("attachment bytes changed")
				}
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || strings.Contains(string(raw), "blind@example.test") || strings.Contains(string(raw), writer) && writer != "" {
				t.Fatal("raw MIME exposed a blind recipient or credential")
			}
			if mode != "standalone" {
				if len(list(other)) != 0 {
					t.Fatal("capture escaped its environment")
				}
				if records, err := storage.ListCorrelatedRecords(ctx, environment, "run-mailgun"); err != nil || len(records) != 1 {
					t.Fatal("correlation was not preserved")
				}
				if mode == "local" {
					w := request(fields, writer, other, "", "127.0.0.1:1234", false, false)
					if w.Code != http.StatusOK || len(list(other)) != 0 {
						t.Fatal("client environment header overrode credential scope")
					}
				}
			}
		})
	}
}

func TestMailgunBoundsAndStandaloneOpenMode(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLogging := config.SendGridAPIKey, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging = oldKey, oldLogging
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "limits.db"), "", false, false, 0
	config.SendGridAPIKey, logger.NoLogging = "", true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	fields := []testField{textField("from", "sender@example.test"), textField("to", "first@example.test"), textField("subject", "Synthetic"), textField("text", "Hello")}
	call := func(method string, items []testField, suffix []byte, contentType string) *httptest.ResponseRecorder {
		t.Helper()
		body, generatedType := testMultipart(t, items)
		body = append(body, suffix...)
		r := httptest.NewRequest(method, "/v3/example.test/messages", bytes.NewReader(body))
		r.ContentLength = -1 // Exercise streamed requests without trusting Content-Length.
		if contentType == "" {
			contentType = generatedType
		}
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		return w
	}
	if w := call(http.MethodGet, fields, nil, ""); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method returned %d", w.Code)
	}
	if w := call(http.MethodPost, fields, nil, "text/plain"); w.Code != http.StatusBadRequest {
		t.Fatalf("wrong content type returned %d", w.Code)
	}
	if w := call(http.MethodPost, append(append([]testField{}, fields...), textField("template", "synthetic")), nil, ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unsupported") {
		t.Fatal("unsupported template did not produce an actionable error")
	}
	if w := call(http.MethodPost, fields, bytes.Repeat([]byte("x"), 10<<20), ""); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized multipart epilogue returned %d", w.Code)
	}
	large := append(append([]testField{}, fields...), testField{name: "attachment", filename: "large.bin", data: bytes.Repeat([]byte("x"), 10<<20)})
	if w := call(http.MethodPost, large, nil, ""); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized attachment returned %d", w.Code)
	}
	recipients := make([]string, 1001)
	for i := range recipients {
		recipients[i] = fmt.Sprintf("person%d@example.test", i)
	}
	many := append([]testField{}, fields...)
	many[1] = textField("to", strings.Join(recipients, ","))
	if w := call(http.MethodPost, many, nil, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("too many recipients returned %d", w.Code)
	}
	many[1] = textField("to", strings.Join(recipients[:1000], ","))
	if w := call(http.MethodPost, many, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("1,000 recipients returned %d", w.Code)
	}
	dupe := append(append([]testField{}, fields...), textField("to", "first@example.test"))
	if w := call(http.MethodPost, dupe, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("valid open standalone request returned %d", w.Code)
	}
	items, err := storage.List(0, 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatal("rejected requests were stored or accepted requests were lost")
	}
	counts := map[int]int{}
	for _, item := range items {
		counts[len(item.To)]++
	}
	if counts[1] != 1 || counts[1000] != 1 {
		t.Fatal("duplicate recipient was not removed or rejected requests were stored")
	}
}
