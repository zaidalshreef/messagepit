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
	"github.com/gorilla/mux"
)

type testField struct {
	name, filename, contentType string
	data                        []byte
}

func TestMailgunVariableHeaderBoundaries(t *testing.T) {
	variables := map[string]string{}
	for i := 0; i < 11; i++ {
		variables[fmt.Sprintf("key%02d", i)] = strings.Repeat("x", 880)
	}
	variables["unicode"] = `مرحبا 😀 "quoted"`
	header, err := encodeVariableHeader(variables)
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(strings.NewReader("X-Mailgun-Variables: " + header + "\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(message.Header.Get("X-Mailgun-Variables")), &decoded); err != nil || !reflect.DeepEqual(decoded, variables) {
		t.Fatal("folded variable header did not round-trip")
	}
	for _, line := range strings.Split("X-Mailgun-Variables: "+header, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("variable header line exceeds 998 bytes: %d", len(line))
		}
	}
	if _, err := encodeVariableHeader(map[string]string{"x": strings.Repeat("x", 944)}); err != nil {
		t.Fatal("variable pair at the size limit was rejected")
	}
	if _, err := encodeVariableHeader(map[string]string{"x": strings.Repeat("x", 945)}); err == nil {
		t.Fatal("variable pair beyond the size limit was accepted")
	}
	variables["over-total"] = strings.Repeat("y", 700)
	if _, err := encodeVariableHeader(variables); err == nil {
		t.Fatal("variables beyond the shared metadata limit were accepted")
	}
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

func TestMailgunCombinedOptionLimit(t *testing.T) {
	base := []testField{textField("from", "sender@example.test"), textField("to", "first@example.test"), textField("subject", "Synthetic"), textField("text", "Hello")}
	options := make([]testField, 0, 20)
	remaining := maxCustomHeaderBytes
	add := func(field testField) {
		options = append(options, field)
		remaining -= len(field.name) + len(field.data)
	}
	for i := 0; i < 11; i++ {
		add(textField(fmt.Sprintf("v:key%02d", i), strings.Repeat("x", 880)))
	}
	add(textField("h:Reply-To", "reply@example.test"))
	for i := 0; remaining > 0; i++ {
		name := fmt.Sprintf("h:X-Budget-%02d", i)
		length := min(880, remaining-len(name))
		if length <= 0 {
			t.Fatal("test could not construct boundary")
		}
		add(textField(name, strings.Repeat("h", length)))
	}
	for _, reverse := range []bool{false, true} {
		for _, extra := range []bool{false, true} {
			fields := append([]testField(nil), base...)
			items := append([]testField(nil), options...)
			if extra {
				last := &items[len(items)-1]
				last.data = append(append([]byte(nil), last.data...), 'h')
			}
			if reverse {
				for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
					items[i], items[j] = items[j], items[i]
				}
			}
			body, contentType := testMultipart(t, append(fields, items...))
			r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
			r.Header.Set("Content-Type", contentType)
			_, err := readMessage(r)
			if (err != nil) != extra {
				t.Fatalf("reverse=%v extra=%v: got error %v", reverse, extra, err)
			}
		}
	}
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
				textField("h:reply-to", "reply@example.test"), textField("subject", "اختبار Mailgun"),
				textField("text", "Synthetic text\nمرحبا"), textField("html", `<p>Synthetic <img src="cid:logo-1"></p>`),
				{name: "attachment", filename: "report.bin", contentType: "application/octet-stream", data: []byte{0, 1, 2, 254, 255}},
				{name: "inline", filename: "logo-1", contentType: "image/png", data: []byte{137, 80, 78, 71, 13, 10, 26, 10, 1}},
				textField("v:case-id", "synthetic-mailgun-metadata"),
				textField("v:language", "مرحبا 😀"),
				textField("v:markup", `<img src=x onerror=alert(1)>`),
				textField("h:X-QA-Trace", "first synthetic value"), textField("h:x-qa-trace", "second synthetic value"),
				textField("h:List-Unsubscribe", "<mailto:unsubscribe@example.test>"),
				textField("h:X-Unsafe", `<img src=x onerror=alert(1)>`),
				textField("o:tag", "QA stage"), textField("o:tag", "qa stage"), textField("o:tag", "مرحبا / <literal>"),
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
				if strings.Contains(w.Body.String(), writer) && writer != "" || strings.Contains(w.Body.String(), "Synthetic text") || strings.Contains(w.Body.String(), "synthetic-mailgun-metadata") {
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
				append(append([]testField{}, fields...), textField("recipient-variables", `null`)),
				append(append([]testField{}, fields...), textField("o:deliverytime", "tomorrow")),
				append(append([]testField{}, fields...), textField("subject", "duplicate")),
				append(append([]testField{}, fields...), textField("to", "not-an-email")),
				append(append([]testField{}, fields...), textField("h:Bcc", "hidden@example.test")),
				append(append([]testField{}, fields...), textField("h:Reply-To", "duplicate@example.test")),
				append(append([]testField{}, fields...), textField("h:From", "other@example.test")),
				append(append([]testField{}, fields...), textField("h:Content-Type", "text/html")),
				append(append([]testField{}, fields...), textField("h:X-Mailgun-Variables", `{}`)),
				append(append([]testField{}, fields...), textField("h:X-MessagePit-Correlation-ID", "other-run")),
				append(append([]testField{}, fields...), textField("h:", "empty name")),
				append(append([]testField{}, fields...), textField("h:Invalid Name", "value")),
				append(append([]testField{}, fields...), textField("h:X-Injection", "value\r\nBcc: hidden@example.test")),
				append(append([]testField{}, fields...), testField{name: "h:X-Invalid-UTF8", data: []byte{0xff}}),
				append(append([]testField{}, fields...), textField("h:X-Large", strings.Repeat("x", 1000))),
				append(append([]testField{}, fields...), testField{name: "h:X-File", filename: "test.txt", data: []byte("value")}),
				append(append([]testField{}, fields...), textField("v:", "empty name")),
				append(append([]testField{}, fields...), textField("v:case-id", "duplicate")),
				append(append([]testField{}, fields...), textField("v:control", "line\nbreak")),
				append(append([]testField{}, fields...), textField("v:long", strings.Repeat("x", 1000))),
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
			verifyTagCaptureRollback(t, db, func() *httptest.ResponseRecorder {
				return request(fields, writer, environment, "run-mailgun", "127.0.0.1:1234", false, false)
			}, mode == "local")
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
			if len(message.CaptureMetadata) != 3 || message.CaptureMetadata["case-id"] != "synthetic-mailgun-metadata" || message.CaptureMetadata["language"] != "مرحبا 😀" || message.CaptureMetadata["markup"] != `<img src=x onerror=alert(1)>` {
				t.Fatal("application variables were not preserved")
			}
			if len(message.Tags) != 3 || !slices.Contains(message.Tags, "QA stage") || !slices.Contains(message.Tags, "qa stage") || !slices.Contains(message.Tags, "مرحبا / <literal>") {
				t.Fatal("multipart application tags were not preserved literally")
			}
			verifyCapturedTagFilter(t, mode, environment, other, items[0].ID, "مرحبا / <literal>")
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
			if err != nil || strings.Contains(string(raw), "blind@example.test") || strings.Contains(string(raw), "QA stage") || strings.Contains(string(raw), writer) && writer != "" {
				t.Fatal("raw MIME exposed a blind recipient, application tag or credential")
			}
			parsed, err := mail.ReadMessage(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			if got := textproto.MIMEHeader(parsed.Header).Values("X-QA-Trace"); !reflect.DeepEqual(got, []string{"first synthetic value", "second synthetic value"}) || parsed.Header.Get("List-Unsubscribe") != "<mailto:unsubscribe@example.test>" || parsed.Header.Get("X-Unsafe") != `<img src=x onerror=alert(1)>` {
				t.Fatal("custom headers were not preserved in order")
			}
			visible := make(map[string]string)
			for _, header := range parsed.Header["X-Mailgun-Variables"] {
				var variables map[string]string
				if err := json.Unmarshal([]byte(header), &variables); err != nil {
					t.Fatal("variable header was not valid JSON")
				}
				for key, value := range variables {
					visible[key] = value
				}
			}
			if len(visible) != 3 || visible["case-id"] != "synthetic-mailgun-metadata" || visible["language"] != "مرحبا 😀" || visible["markup"] != `<img src=x onerror=alert(1)>` {
				t.Fatal("application variables were not visible in raw MIME")
			}
			var matches []storage.MessageSummary
			if mode == "standalone" {
				matches, _, err = storage.Search("synthetic-mailgun-metadata", "", 0, 0, 10)
			} else {
				matches, _, err = storage.SearchEnvironmentMessages(environment, "synthetic-mailgun-metadata", "", 0, 0, 10)
			}
			if err != nil || len(matches) != 1 || matches[0].ID != items[0].ID {
				t.Fatal("application variables were not searchable")
			}
			if mode != "standalone" {
				if len(list(other)) != 0 {
					t.Fatal("capture escaped its environment")
				}
				matches, _, err = storage.SearchEnvironmentMessages(other, "synthetic-mailgun-metadata", "", 0, 0, 10)
				if err != nil || len(matches) != 0 {
					t.Fatal("variable search escaped its environment")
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
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			reopened, err := storage.ReadMessage(items[0].ID)
			if err != nil || reopened.CaptureMetadata["case-id"] != "synthetic-mailgun-metadata" || !slices.Contains(reopened.Tags, "مرحبا / <literal>") {
				t.Fatal("application variables or tags did not survive database restart")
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
	variables := append([]testField{}, fields...)
	for i := 0; i < 11; i++ {
		variables = append(variables, textField(fmt.Sprintf("v:key%02d", i), strings.Repeat("x", 880)))
	}
	if w := call(http.MethodPost, variables, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("folded variable header capture returned %d", w.Code)
	}
	oversizedVariables := append(append([]testField{}, variables...), textField("v:over-total", strings.Repeat("y", 700)))
	if w := call(http.MethodPost, oversizedVariables, nil, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("oversized variables returned %d", w.Code)
	}
	limitHeader := append(append([]testField{}, fields...), textField("h:X-Limit", strings.Repeat("x", 989)))
	if w := call(http.MethodPost, limitHeader, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("998-byte custom header line returned %d", w.Code)
	}
	limitHeader[len(limitHeader)-1] = textField("h:X-Limit", strings.Repeat("x", 990))
	if w := call(http.MethodPost, limitHeader, nil, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("overlong custom header line returned %d", w.Code)
	}
	manyHeaders := append([]testField{}, fields...)
	for i := 0; i < 18; i++ {
		manyHeaders = append(manyHeaders, textField(fmt.Sprintf("h:X-Header-%02d", i), strings.Repeat("h", 880)))
	}
	if w := call(http.MethodPost, manyHeaders, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("bounded custom headers returned %d", w.Code)
	}
	mixedOptions := append([]testField{}, variables...)
	for i := 0; i < 8; i++ {
		mixedOptions = append(mixedOptions, textField(fmt.Sprintf("h:X-Mixed-%02d", i), strings.Repeat("h", 880)))
	}
	if w := call(http.MethodPost, mixedOptions, nil, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("oversized combined custom headers and variables returned %d", w.Code)
	}
	manyHeaders = append(manyHeaders, textField("h:X-Over-Total", strings.Repeat("h", 880)))
	if w := call(http.MethodPost, manyHeaders, nil, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("oversized custom headers returned %d", w.Code)
	}
	items, err := storage.List(0, 0, 10)
	if err != nil || len(items) != 5 {
		t.Fatal("rejected requests were stored or accepted requests were lost")
	}
	counts := map[int]int{}
	variableCaptures := 0
	for _, item := range items {
		counts[len(item.To)]++
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(message.CaptureMetadata) == 11 && message.CaptureMetadata["key00"] == strings.Repeat("x", 880) {
			variableCaptures++
		}
	}
	if counts[1] != 4 || counts[1000] != 1 || variableCaptures != 1 {
		t.Fatal("duplicate recipient was not removed or rejected requests were stored")
	}
}
