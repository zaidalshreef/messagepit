package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMailgunMIMECaptureAndRecovery(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLogging := config.SendGridAPIKey, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging = oldKey, oldLogging
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "mime.db"), "", mode == "local", mode == "open", 0
			config.SendGridAPIKey, logger.NoLogging = "", true
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var environment, other, writer, viewer string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic MIME")
				if err != nil {
					t.Fatal(err)
				}
				for index, target := range []*string{&environment, &other} {
					project, err := storage.CreateProject(ctx, group.ID, []string{"MIME project A", "MIME project B"}[index])
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatal("could not create synthetic environment")
					}
					*target = envs[0].ID
				}
			}
			if mode == "local" {
				_, writer, _ = storage.IssueServiceToken(ctx, environment, "writer", access.Developer, time.Hour)
				_, viewer, _ = storage.IssueServiceToken(ctx, environment, "viewer", access.Viewer, time.Hour)
				if writer == "" || viewer == "" {
					t.Fatal("could not issue synthetic credentials")
				}
			}
			raw := "From: sender@example.test\r\nTo: visible@example.test\r\nCc: copy@example.test\r\n" +
				"Bcc: first@example.test,\r\n second@example.test\r\nResent-Bcc: resent@example.test\r\nMessage-ID: <synthetic@example.test>\r\n" +
				"Subject: Synthetic MIME\r\nX-MessagePit-Correlation-ID: from-mime\r\nX-Synthetic: unchanged\r\n" +
				"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=fixture\r\n\r\n" +
				"--fixture\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello مرحبا\r\n" +
				"--fixture\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=fixture.bin\r\n" +
				"Content-Transfer-Encoding: base64\r\n\r\nAAEC/v8=\r\n--fixture--\r\n"
			if mode == "open" {
				raw = strings.ReplaceAll(raw, "\r\n", "\n")
			}
			fields := []testField{
				textField("to", "visible@example.test, copy@example.test, envelope@example.test"),
				textField("to", "VISIBLE@example.test"),
				{name: "message", filename: "message.eml", data: []byte(raw)},
				textField("h:X-Synthetic", "mime-form-first"), textField("h:x-synthetic", "mime-form-second"),
				textField("h:reply-to", "reply@example.test"), textField("h:List-Unsubscribe", "<mailto:unsubscribe@example.test>"),
				textField("o:tag", "QA stage"), textField("o:tag", "qa stage"), textField("o:tag", "مرحبا / <literal>"),
			}
			request := func(items []testField, token, env, correlation string) *httptest.ResponseRecorder {
				t.Helper()
				body, contentType := testMultipart(t, items)
				r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages.mime", bytes.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", contentType)
				if token != "" {
					r.SetBasicAuth("api", token)
				}
				if env != "" {
					r.Header.Set("X-DevLab-Environment", env)
				}
				if correlation != "" {
					r.Header.Set(storage.CorrelationHeader, correlation)
				}
				w := httptest.NewRecorder()
				CreateMIMEMessage(w, r)
				return w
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
			if mode == "local" && request(fields, viewer, environment, "").Code != http.StatusUnauthorized {
				t.Fatal("viewer credential accepted")
			}
			invalid := [][]testField{
				nil,
				{textField("to", "visible@example.test")},
				{{name: "message", data: []byte(raw)}},
				{textField("to", "not an address"), {name: "message", data: []byte(raw)}},
				{textField("to", "visible@example.test"), {name: "message", data: []byte("not a MIME message")}},
				{textField("to", "visible@example.test"), {name: "message", data: []byte(raw)}, textField("o:deliverytime", "tomorrow")},
				{textField("to", "visible@example.test"), {name: "message", data: []byte(raw)}, {name: "message", data: []byte(raw)}},
				{textField("to", "visible@example.test"), {name: "message", data: []byte("Message-ID: <duplicate@example.test>\r\n" + raw)}},
				{textField("to", strings.Repeat("visible@example.test,", 1000)+"visible@example.test"), {name: "message", data: []byte(raw)}},
				append(append([]testField{}, fields...), textField("h:Bcc", "hidden@example.test")),
				append(append([]testField{}, fields...), textField("h:Content-Type", "text/html")),
				append(append([]testField{}, fields...), textField("h:X-Mailgun-Variables", `{}`)),
				append(append([]testField{}, fields...), textField("h:X-MessagePit-Correlation-ID", "other-run")),
				append(append([]testField{}, fields...), textField("h:Reply-To", "second@example.test")),
				append(append([]testField{}, fields...), textField("h:X-Injection", "value\r\nBcc: hidden@example.test")),
				append(append([]testField{}, fields...), textField("h:X-Large", strings.Repeat("x", 1000))),
				append(append([]testField{}, fields...), testField{name: "h:X-Invalid-UTF8", data: []byte{0xff}}),
				{textField("to", "visible@example.test"), {name: "message", data: []byte("Reply-To: original@example.test\r\n" + raw)}, textField("h:Reply-To", "other@example.test")},
			}
			tooManyHeaders := append([]testField{}, fields...)
			for i := 0; i < 19; i++ {
				tooManyHeaders = append(tooManyHeaders, textField("h:X-Long", strings.Repeat("h", 880)))
			}
			invalid = append(invalid, tooManyHeaders)
			var tooManyParts strings.Builder
			tooManyParts.WriteString("From: sender@example.test\r\nContent-Type: multipart/mixed; boundary=limit\r\n\r\n")
			for i := 0; i < 1001; i++ {
				tooManyParts.WriteString("--limit\r\nContent-Type: text/plain\r\n\r\nSynthetic\r\n")
			}
			tooManyParts.WriteString("--limit--\r\n")
			invalid = append(invalid, []testField{textField("to", "visible@example.test"), {name: "message", data: []byte(tooManyParts.String())}})
			for _, items := range invalid {
				if w := request(items, writer, environment, ""); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid MIME request returned %d", w.Code)
				}
			}
			if mode != "standalone" {
				badCorrelation := strings.Replace(raw, "from-mime", "invalid correlation", 1)
				if w := request([]testField{textField("to", "visible@example.test"), {name: "message", data: []byte(badCorrelation)}}, writer, environment, ""); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid MIME correlation returned %d", w.Code)
				}
			}
			if len(list(environment)) != 0 {
				t.Fatal("rejected request was stored")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			verifyTagCaptureRollback(t, db, func() *httptest.ResponseRecorder {
				return request(fields, writer, environment, "request-run")
			}, mode == "local")
			if _, err := db.Exec(`CREATE TRIGGER reject_mime BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := request(fields, writer, environment, "request-run"); w.Code != http.StatusInternalServerError || len(list(environment)) != 0 {
				t.Fatal("failed storage did not return an error without a capture")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_mime`); err != nil {
				t.Fatal(err)
			}
			w := request(fields, writer, environment, "request-run")
			var result struct{ ID, Message string }
			if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID != "<synthetic@example.test>" {
				t.Fatalf("MIME capture failed: HTTP %d", w.Code)
			}
			items := list(environment)
			if len(items) != 1 {
				t.Fatalf("stored %d messages", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil {
				t.Fatalf("MIME capture could not be read: %v", err)
			}
			if message.MessageID != "synthetic@example.test" || message.Subject != "Synthetic MIME" || len(message.To) != 1 || len(message.Cc) != 1 || len(message.ReplyTo) != 1 || message.ReplyTo[0].Address != "reply@example.test" || len(message.Attachments) != 1 || !strings.Contains(message.Text, "مرحبا") {
				t.Fatalf("MIME content, recipients or attachment was lost: To=%d Cc=%d Bcc=%d ReplyTo=%d attachments=%d", len(message.To), len(message.Cc), len(message.Bcc), len(message.ReplyTo), len(message.Attachments))
			}
			var blind []string
			for _, address := range message.Bcc {
				blind = append(blind, address.Address)
			}
			slices.Sort(blind)
			if !reflect.DeepEqual(blind, []string{"VISIBLE@example.test", "envelope@example.test", "first@example.test", "resent@example.test", "second@example.test"}) {
				t.Fatalf("unexpected blind recipient identities: %v", blind)
			}
			if len(message.Tags) != 3 || !slices.Contains(message.Tags, "QA stage") || !slices.Contains(message.Tags, "qa stage") || !slices.Contains(message.Tags, "مرحبا / <literal>") {
				t.Fatal("MIME application tags were not preserved literally")
			}
			verifyCapturedTagFilter(t, mode, environment, other, items[0].ID, "مرحبا / <literal>")
			part, err := storage.GetAttachmentPart(items[0].ID, message.Attachments[0].PartID)
			if err != nil || !bytes.Equal(part.Content, []byte{0, 1, 2, 254, 255}) {
				t.Fatal("MIME attachment bytes changed")
			}
			stored, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || bytes.Contains(bytes.ToLower(stored), []byte("bcc:")) || bytes.Contains(stored, []byte("first@example.test")) || bytes.Contains(stored, []byte("QA stage")) || !bytes.Contains(stored, []byte("X-Synthetic: unchanged")) {
				t.Fatal("raw MIME did not preserve headers or exposed blind recipients")
			}
			parsed, err := mail.ReadMessage(bytes.NewReader(stored))
			if err != nil || !reflect.DeepEqual(textproto.MIMEHeader(parsed.Header).Values("X-Synthetic"), []string{"mime-form-first", "mime-form-second", "unchanged"}) || parsed.Header.Get("List-Unsubscribe") != "<mailto:unsubscribe@example.test>" {
				t.Fatal("MIME form headers were not appended while preserving original fields")
			}
			if mode != "standalone" {
				if len(list(other)) != 0 {
					t.Fatal("capture escaped its environment")
				}
				if records, err := storage.ListCorrelatedRecords(ctx, environment, "request-run"); err != nil || len(records) != 1 {
					t.Fatal("request correlation was not applied")
				}
			}
			withoutID := strings.Replace(raw, "Message-ID: <synthetic@example.test>", "X-Synthetic-ID: none", 1)
			w = request([]testField{textField("to", "visible@example.test"), {name: "message", data: []byte(withoutID)}}, writer, environment, "")
			result = struct{ ID, Message string }{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !strings.HasSuffix(result.ID, "@devlab.invalid>") {
				t.Fatal("missing MIME message ID was not generated")
			}
		})
	}
}

func TestMailgunMIMERequestLimits(t *testing.T) {
	oldLocal, oldOpen, oldKey := config.LocalAuth, config.OpenWorkspace, config.SendGridAPIKey
	config.LocalAuth, config.OpenWorkspace, config.SendGridAPIKey = false, false, ""
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace, config.SendGridAPIKey = oldLocal, oldOpen, oldKey })
	// Streamed suffix bytes must count toward the request budget, even after the last boundary.
	body, contentType := testMultipart(t, []testField{textField("to", "visible@example.test"), {name: "message", data: []byte("From: sender@example.test\r\n\r\nbody")}})
	body = append(body, bytes.Repeat([]byte("x"), 10<<20)...)
	r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages.mime", bytes.NewReader(body))
	r.ContentLength = -1
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	CreateMIMEMessage(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized streamed MIME request returned %d", w.Code)
	}
}
