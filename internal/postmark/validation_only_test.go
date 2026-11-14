package postmark

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

type validationFixture struct {
	mode, env, other, tokenID, writer, viewer string
	db                                        *sql.DB
}

func newValidationFixture(t *testing.T, mode string) validationFixture {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldPolicy, oldLogging := config.SendGridAPIKey, config.ScopedEmailCallbackPolicyFile, logger.NoLogging
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "validation.db"), "", mode == "local", mode == "open", 0
	config.SendGridAPIKey, config.ScopedEmailCallbackPolicyFile, logger.NoLogging = "", "", true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, config.ScopedEmailCallbackPolicyFile, logger.NoLogging = oldKey, oldPolicy, oldLogging
	})
	f := validationFixture{mode: mode}
	if mode != "standalone" {
		ctx := context.Background()
		group, err := storage.CreateGroup(ctx, "Synthetic validation")
		if err != nil {
			t.Fatal(err)
		}
		for i, target := range []*string{&f.env, &f.other} {
			project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", i))
			if err != nil {
				t.Fatal(err)
			}
			envs, err := storage.ListProjectEnvironments(ctx, project.ID)
			if err != nil || len(envs) != 1 {
				t.Fatal("fixture environment missing")
			}
			*target = envs[0].ID
		}
		if mode == "local" {
			writer, secret, err := storage.IssueServiceToken(ctx, f.env, "writer", access.Developer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			f.tokenID, f.writer = writer.ID, secret
			_, f.viewer, err = storage.IssueServiceToken(ctx, f.env, "viewer", access.Viewer, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
		}
		policy := `{"targets":[{"environment_id":"` + f.env + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
		config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "callbacks.json")
		if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	f.db, err = sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.Close() })
	return f
}

func (f validationFixture) request(path, body, secret string, options ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", f.env)
	}
	for _, value := range options {
		r.Header.Add("X-DevLab-Validate-Only", value)
	}
	w := httptest.NewRecorder()
	switch path {
	case "/email/batch":
		CreateBatch(w, r)
	case "/email/withTemplate":
		CreateTemplateMessage(w, r)
	default:
		CreateMessage(w, r)
	}
	return w
}

func (f validationFixture) assertEmpty(t *testing.T) {
	t.Helper()
	for _, table := range []string{"mailbox", "scheduled_emails", "email_callback_jobs"} {
		var count int
		if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s has %d records: %v", table, count, err)
		}
	}
}

const validValidationMessage = `{"From":"sender@example.test","To":"recipient@example.test","Subject":"Test","TextBody":"Synthetic"}`

func TestValidationOnlyRequests(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			if mode != "local" {
				if w := f.request("/email", validValidationMessage, "postmark_api_test", "false"); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
					t.Fatalf("test token returned %d: %s", w.Code, w.Body.String())
				}
				f.assertEmpty(t)
				batch := `[` + validValidationMessage + `,{"From":"sender@example.test","To":"invalid","TextBody":"body"}]`
				var results []result
				if w := f.request("/email/batch", batch, "POSTMARK_API_TEST"); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 2 || results[0].ErrorCode != 0 || results[1].ErrorCode == 0 {
					t.Fatalf("test-token batch returned %d: %s", w.Code, w.Body.String())
				}
				f.assertEmpty(t)
				if w := f.request("/email/withTemplate", `{}`, "POSTMARK_API_TEST"); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("test token used a template: %d", w.Code)
				}
			} else if w := f.request("/email", validValidationMessage, "POSTMARK_API_TEST"); w.Code != http.StatusUnauthorized {
				t.Fatalf("test token bypassed authentication: %d", w.Code)
			}
			if mode == "standalone" {
				config.SendGridAPIKey, f.writer = "synthetic-configured-key", "synthetic-configured-key"
				if w := f.request("/email", validValidationMessage, "POSTMARK_API_TEST"); w.Code != http.StatusUnauthorized {
					t.Fatalf("test token bypassed standalone authentication: %d", w.Code)
				}
			}
			if mode != "local" {
				for _, tokens := range [][]string{{"POSTMARK_API_TEST", "other"}, {"POSTMARK_API_TEST, other"}} {
					r := httptest.NewRequest(http.MethodPost, "/email", strings.NewReader(validValidationMessage))
					r.RemoteAddr = "127.0.0.1:1234"
					r.Header.Set("Content-Type", "application/json")
					if mode == "open" {
						r.Header.Set("X-DevLab-Environment", f.env)
					}
					for _, token := range tokens {
						r.Header.Add(tokenHeader, token)
					}
					w := httptest.NewRecorder()
					CreateMessage(w, r)
					if w.Code != http.StatusUnauthorized {
						t.Fatalf("ambiguous test token returned %d", w.Code)
					}
				}
				f.assertEmpty(t)
			}
			w := f.request("/email", validValidationMessage, f.writer, "true")
			var one result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &one) != nil || one.ErrorCode != 0 || one.MessageID == "" || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
				t.Fatalf("validation returned %d: %s", w.Code, w.Body.String())
			}
			batch := `[` + validValidationMessage + `,{"From":"sender@example.test","To":"invalid","TextBody":"body"},` + validValidationMessage + `]`
			w = f.request("/email/batch", batch, f.writer, "true")
			var results []result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode == 0 || results[2].ErrorCode != 0 {
				t.Fatalf("batch validation returned %d: %s", w.Code, w.Body.String())
			}
			f.assertEmpty(t)
			for _, option := range [][]string{{""}, {"yes"}, {"true,false"}, {"true", "false"}} {
				if w := f.request("/email", validValidationMessage, f.writer, option...); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("invalid validation option %q returned %d", option, w.Code)
				}
				f.assertEmpty(t)
			}
			if mode == "local" {
				if w := f.request("/email", validValidationMessage, f.viewer, "true"); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer validated a request: %d", w.Code)
				}
			}
			if _, err := f.db.Exec(`CREATE TRIGGER fail_validation_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := f.request("/email", validValidationMessage, f.writer, "true"); w.Code != http.StatusOK {
				t.Fatalf("validation attempted a write: %d", w.Code)
			}
			if w := f.request("/email", validValidationMessage, f.writer, "false"); w.Code != http.StatusInternalServerError {
				t.Fatalf("capture failure returned %d", w.Code)
			}
			f.assertEmpty(t)
			if _, err := f.db.Exec(`DROP TRIGGER fail_validation_capture`); err != nil {
				t.Fatal(err)
			}
			if w := f.request("/email", validValidationMessage, f.writer, "false"); w.Code != http.StatusOK || storage.CountTotal() != 1 {
				t.Fatalf("ordinary capture recovery returned %d, count %d", w.Code, storage.CountTotal())
			}
			if mode != "standalone" {
				var count int
				if err := f.db.QueryRow("SELECT COUNT(*) FROM email_callback_jobs").Scan(&count); err != nil || count != 1 {
					t.Fatalf("ordinary capture produced %d callback jobs: %v", count, err)
				}
			}
		})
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
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	_, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "{{#each items}}{{.}}{{/each}}"})
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateModel":{"name":"test","items":["one"]}}`
	if w := f.request("/email/withTemplate", payload, f.writer, "true"); w.Code != http.StatusOK {
		t.Fatalf("template validation returned %d: %s", w.Code, w.Body.String())
	}
	_, other, err := storage.IssueServiceToken(ctx, f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email/withTemplate", payload, other, "true"); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("another environment used a template: %d", w.Code)
	}
	body := &validationReadHook{reader: strings.NewReader(payload), once: func() error {
		return storage.RevokeServiceToken(ctx, f.env, f.tokenID)
	}}
	r := httptest.NewRequest(http.MethodPost, "/email/withTemplate", body)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(tokenHeader, f.writer)
	r.Header.Set("X-DevLab-Validate-Only", "true")
	w := httptest.NewRecorder()
	CreateTemplateMessage(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("in-flight revocation returned %d", w.Code)
	}
	f.assertEmpty(t)
}
