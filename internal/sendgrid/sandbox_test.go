package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

type validationReadHook struct {
	reader io.Reader
	once   func() error
}

func (r *validationReadHook) Read(p []byte) (int, error) {
	if r.once != nil {
		fn := r.once
		r.once = nil
		if err := fn(); err != nil {
			return 0, err
		}
	}
	return r.reader.Read(p)
}

func TestValidationOnlyEmail(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			if mode != "standalone" {
				policy := `{"targets":[{"environment_id":"` + f.environment + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
				config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "callbacks.json")
				if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
					t.Fatal(err)
				}
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			assertEmpty := func() {
				t.Helper()
				if got := storage.CountTotal(); got != 0 {
					t.Fatalf("validation-only request stored %d messages", got)
				}
				for _, table := range []string{"scheduled_emails", "email_callback_jobs"} {
					var count int
					if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
						t.Fatalf("%s has %d records: %v", table, count, err)
					}
				}
			}
			enabled := json.RawMessage(`{"sandbox_mode":{"enable":true}}`)
			for _, future := range []bool{false, true} {
				fields := map[string]any{"mail_settings": enabled}
				if future {
					fields["send_at"] = time.Now().Add(time.Hour).Unix()
				}
				if w := f.request(validPayload(t, fields)); w.Code != http.StatusOK || w.Body.Len() != 0 {
					t.Fatalf("enabled future=%v returned %d: %s", future, w.Code, w.Body.String())
				}
				assertEmpty()
			}
			for name, settings := range map[string]string{
				"null settings": `null`, "non-object": `[]`, "null sandbox": `{"sandbox_mode":null}`,
				"missing flag": `{"sandbox_mode":{}}`, "null flag": `{"sandbox_mode":{"enable":null}}`,
				"string flag": `{"sandbox_mode":{"enable":"true"}}`, "duplicate flag": `{"sandbox_mode":{"enable":true,"Enable":false}}`,
				"duplicate sandbox":              `{"sandbox_mode":{"enable":true},"Sandbox_Mode":{"enable":false}}`,
				"unknown sandbox field":          `{"sandbox_mode":{"enable":true,"unknown":1}}`,
				"unsupported additional setting": `{"sandbox_mode":{"enable":true},"footer":{"enable":true}}`,
			} {
				w := f.request(validPayload(t, map[string]any{"mail_settings": json.RawMessage(settings)}))
				if w.Code != http.StatusBadRequest {
					t.Fatalf("%s returned %d: %s", name, w.Code, w.Body.String())
				}
				assertEmpty()
			}
			invalid := validPayload(t, map[string]any{"mail_settings": enabled, "from": map[string]string{"email": "not-an-email"}})
			if w := f.request(invalid); w.Code != http.StatusBadRequest {
				t.Fatalf("invalid sender returned %d", w.Code)
			}
			missingBody := validPayload(t, map[string]any{"mail_settings": enabled, "content": []any{}})
			if w := f.request(missingBody); w.Code != http.StatusBadRequest {
				t.Fatalf("missing content returned %d", w.Code)
			}
			assertEmpty()
			if mode == "local" {
				unauthorized := f
				unauthorized.secret = ""
				if w := unauthorized.request(validPayload(t, map[string]any{"mail_settings": enabled})); w.Code != http.StatusUnauthorized {
					t.Fatalf("missing credential returned %d", w.Code)
				}
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized.secret = viewer
				if w := unauthorized.request(validPayload(t, map[string]any{"mail_settings": enabled})); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer credential returned %d", w.Code)
				}
				assertEmpty()
			}
			disabled := json.RawMessage(`{"sandbox_mode":{"enable":false}}`)
			if _, err := db.Exec(`CREATE TRIGGER reject_validation_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := f.request(validPayload(t, map[string]any{"mail_settings": enabled})); w.Code != http.StatusOK {
				t.Fatalf("validation attempted storage: %d", w.Code)
			}
			if w := f.request(validPayload(t, map[string]any{"mail_settings": disabled})); w.Code != http.StatusInternalServerError {
				t.Fatalf("capture storage failure returned %d", w.Code)
			}
			assertEmpty()
			if _, err := db.Exec(`DROP TRIGGER reject_validation_capture`); err != nil {
				t.Fatal(err)
			}
			if w := f.request(validPayload(t, map[string]any{"mail_settings": disabled})); w.Code != http.StatusAccepted || storage.CountTotal() != 1 {
				t.Fatalf("disabled validation-only request returned %d, captures=%d", w.Code, storage.CountTotal())
			}
			if mode != "standalone" {
				var jobs int
				if err := db.QueryRow("SELECT COUNT(*) FROM email_callback_jobs").Scan(&jobs); err != nil || jobs != 1 {
					t.Fatalf("ordinary capture generated %d callback jobs: %v", jobs, err)
				}
			}
		})
	}
}

func TestValidationOnlyEmailRejectsExcessNestedMIME(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	var nested strings.Builder
	for i := 0; i < 1001; i++ {
		nested.WriteString("--inner\r\nContent-Type: text/plain\r\n\r\nsynthetic\r\n")
	}
	nested.WriteString("--inner--\r\n")
	fields := map[string]any{
		"mail_settings": json.RawMessage(`{"sandbox_mode":{"enable":true}}`),
		"content":       []map[string]string{{"type": "multipart/mixed; boundary=inner", "value": nested.String()}},
	}
	if w := f.request(validPayload(t, fields)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too many MIME parts") {
		t.Fatalf("nested MIME limit returned %d: %s", w.Code, w.Body.String())
	}
	if storage.CountTotal() != 0 {
		t.Fatal("invalid MIME was captured")
	}
}

func TestValidationOnlyEmailScopedTemplate(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer})
	template, err := storage.CreateEmailTemplate(actor, f.environment, storage.EmailTemplate{
		Name: "Validation", Subject: "Hello {{name}}", Text: "{{#each items}}{{.}}{{/each}}",
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := func(items any) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"from": map[string]string{"email": "sender@example.test"}, "template_id": template.ID,
			"mail_settings":    json.RawMessage(`{"sandbox_mode":{"enable":true}}`),
			"personalizations": []map[string]any{{"to": []map[string]string{{"email": "recipient@example.test"}}, "dynamic_template_data": map[string]any{"name": "Test", "items": items}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	if w := f.request(payload([]string{"one"})); w.Code != http.StatusOK {
		t.Fatalf("template validation returned %d: %s", w.Code, w.Body.String())
	}
	if w := f.request(payload("not an array")); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid template data returned %d", w.Code)
	}
	_, otherSecret, err := storage.IssueServiceToken(ctx, f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other := f
	other.secret = otherSecret
	if w := other.request(payload([]string{"one"})); w.Code != http.StatusBadRequest {
		t.Fatalf("other environment used template: %d", w.Code)
	}
	body := &validationReadHook{reader: strings.NewReader(payload([]string{"one"})), once: func() error {
		return storage.RevokeServiceToken(ctx, f.environment, f.tokenID)
	}}
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", body)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Authorization", "Bearer "+f.secret)
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusUnauthorized || storage.CountTotal() != 0 {
		t.Fatalf("revoked credential returned %d, captures=%d", w.Code, storage.CountTotal())
	}
}

func TestValidationOnlyHeader(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			request := func(body string, options ...string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", f.environment)
				} else if mode == "local" {
					r.Header.Set("Authorization", "Bearer "+f.secret)
				}
				for _, option := range options {
					r.Header.Add("X-DevLab-Validate-Only", option)
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			body := validPayload(t, map[string]any{"send_at": time.Now().Add(time.Hour).Unix(), "mail_settings": json.RawMessage(`{"sandbox_mode":{"enable":false}}`)})
			if w := request(body, "true"); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
				t.Fatalf("validation returned %d: %s", w.Code, w.Body.String())
			}
			for _, options := range [][]string{{"yes"}, {"true", "false"}} {
				if w := request(body, options...); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid header returned %d", w.Code)
				}
			}
			unsupported := validPayload(t, map[string]any{"mail_settings": json.RawMessage(`{"footer":{"enable":true}}`)})
			if w := request(unsupported, "true"); w.Code != http.StatusBadRequest {
				t.Fatalf("unsupported setting returned %d", w.Code)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 0 || storage.CountTotal() != 0 {
				t.Fatal("validation-only or invalid request created a capture or scheduled job")
			}
			if w := request(validPayload(t, nil), "false"); w.Code != http.StatusAccepted || storage.CountTotal() != 1 {
				t.Fatalf("normal capture returned %d", w.Code)
			}
		})
	}
}
