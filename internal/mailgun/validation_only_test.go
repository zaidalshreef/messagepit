package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestValidationOnlyEmailFormats(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"multipart", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				oldPolicy := config.ScopedEmailCallbackPolicyFile
				t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
				config.ScopedEmailCallbackPolicyFile = ""
				if mode != "standalone" {
					policy := `{"targets":[{"environment_id":"` + h.env + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
					config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "callbacks.json")
					if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
						t.Fatal(err)
					}
				}
				fields := []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Test"), textField("text", "Synthetic")}
				if format == "mime" {
					fields = []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Test\r\n\r\nSynthetic")}}
				}
				request := func(items []testField, secret string, options ...string) *httptest.ResponseRecorder {
					body, contentType := testMultipart(t, items)
					r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
					r.RemoteAddr = "127.0.0.1:1234"
					r.Header.Set("Content-Type", contentType)
					if mode == "open" {
						r.Header.Set("X-DevLab-Environment", h.env)
					}
					if secret != "" {
						r.SetBasicAuth("api", secret)
					}
					for _, option := range options {
						r.Header.Add("X-DevLab-Validate-Only", option)
					}
					w := httptest.NewRecorder()
					if format == "mime" {
						CreateMIMEMessage(w, r)
					} else {
						CreateMessage(w, r)
					}
					return w
				}
				scheduled := append(append([]testField{}, fields...), textField("o:deliverytime", time.Now().Add(time.Hour).Format(time.RFC1123Z)))
				if w := request(scheduled, h.writer, "true"); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" || w.Header().Get("X-MIM-DevLab-Scheduled-ID") != "" {
					t.Fatalf("scheduled validation returned %d: %s", w.Code, w.Body.String())
				}
				for _, options := range [][]string{{"yes"}, {"true", "false"}} {
					if w := request(fields, h.writer, options...); w.Code != http.StatusBadRequest {
						t.Fatalf("invalid validation option returned %d", w.Code)
					}
				}
				if mode == "local" && request(fields, h.viewer, "true").Code != http.StatusUnauthorized {
					t.Fatal("viewer was allowed to validate")
				}
				queued, err := storage.ListScheduledEmails(context.Background(), h.env)
				if err != nil || len(queued) != 0 || storage.CountTotal() != 0 {
					t.Fatal("validation created an inbox or scheduled record")
				}
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				var callbacks int
				if err := db.QueryRow("SELECT COUNT(*) FROM email_callback_jobs").Scan(&callbacks); err != nil || callbacks != 0 {
					t.Fatalf("validation created %d callback jobs: %v", callbacks, err)
				}
				if _, err := db.Exec(`CREATE TRIGGER fail_validation_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
					t.Fatal(err)
				}
				if w := request(fields, h.writer, "true"); w.Code != http.StatusOK {
					t.Fatalf("validation attempted storage: %d", w.Code)
				}
				if w := request(fields, h.writer, "false"); w.Code != http.StatusInternalServerError {
					t.Fatalf("capture failure returned %d", w.Code)
				}
				if _, err := db.Exec(`DROP TRIGGER fail_validation_capture`); err != nil {
					t.Fatal(err)
				}
				if w := request(fields, h.writer, "false"); w.Code != http.StatusOK || storage.CountTotal() != 1 {
					t.Fatalf("capture did not recover: %d", w.Code)
				}
				if mode != "standalone" {
					if err := db.QueryRow("SELECT COUNT(*) FROM email_callback_jobs").Scan(&callbacks); err != nil || callbacks != 1 {
						t.Fatalf("normal capture created %d callback jobs: %v", callbacks, err)
					}
				}
			})
		}
	}
}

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

func TestValidationOnlyTemplateAndRevocation(t *testing.T) {
	h := newTemplateHarness(t, "local")
	h.add(storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Synthetic"})
	fields := templateFields("welcome")
	body, contentType := testMultipart(t, fields)
	request := func(secret string, source io.Reader) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", source)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("X-DevLab-Validate-Only", "true")
		r.SetBasicAuth("api", secret)
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		return w
	}
	if w := request(h.writer, bytes.NewReader(body)); w.Code != http.StatusOK {
		t.Fatalf("template validation returned %d: %s", w.Code, w.Body.String())
	}
	if w := request(h.otherWriter, bytes.NewReader(body)); w.Code != http.StatusBadRequest {
		t.Fatalf("another environment used a template: %d", w.Code)
	}
	reader := &validationReadHook{reader: bytes.NewReader(body), once: func() error {
		return storage.RevokeServiceToken(context.Background(), h.env, h.token.ID)
	}}
	if w := request(h.writer, reader); w.Code != http.StatusUnauthorized {
		t.Fatalf("in-flight revocation returned %d", w.Code)
	}
	if storage.CountTotal() != 0 {
		t.Fatal("template validation created a capture")
	}
}
