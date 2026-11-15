package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func suppressionActor(f scheduledJSONFixture) context.Context {
	ctx := context.Background()
	if f.mode == "open" {
		return websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	}
	return websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer})
}

func suppressionRequest(f scheduledJSONFixture, body string, validate bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", f.environment)
	}
	if f.secret != "" {
		r.Header.Set("Authorization", "Bearer "+f.secret)
	}
	if validate {
		r.Header.Set(mailadapter.ValidationOnlyHeader, "true")
	}
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	return w
}

func suppressionPayload(t *testing.T, target string, scheduled bool, settings map[string]any) string {
	t.Helper()
	first := map[string]any{"to": []map[string]string{{"email": "first@example.test"}}}
	second := map[string]any{"to": []map[string]string{{"email": "second@example.test"}}}
	switch target {
	case "to":
		second["to"] = []map[string]string{{"email": `"blocked"@EXAMPLE.test`}}
	case "cc", "bcc":
		second[target] = []map[string]string{{"email": "QA <blocked@EXAMPLE.test>"}}
	case "setting-bcc":
		if settings == nil {
			settings = map[string]any{}
		}
		settings["bcc"] = map[string]any{"enable": true, "email": `"blocked"@EXAMPLE.test`}
	}
	if scheduled {
		first["send_at"] = time.Now().Add(-time.Minute).Unix()
		second["send_at"] = time.Now().Add(time.Hour).Unix()
	}
	fields := map[string]any{"personalizations": []map[string]any{first, second}}
	if settings != nil {
		fields["mail_settings"] = settings
	}
	return validPayload(t, fields)
}

func TestScopedJSONSuppressionAndBypass(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			identityPolicy(t, f)
			actor := suppressionActor(f)
			if changes, err := storage.ChangeEmailSuppressions(actor, f.environment, []string{"blocked@example.test"}, false); err != nil || len(changes) != 1 || !changes[0].Valid {
				t.Fatalf("create suppression: %v", err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			for _, target := range []string{"to", "cc", "bcc", "setting-bcc"} {
				for _, scheduled := range []bool{false, true} {
					for _, explicitFalse := range []bool{false, true} {
						var settings map[string]any
						if explicitFalse {
							settings = map[string]any{"bypass_list_management": map[string]any{"enable": false}}
						}
						body := suppressionPayload(t, target, scheduled, settings)
						w := suppressionRequest(f, body, false)
						var response struct{ Errors []struct{ Message string } }
						if w.Code != http.StatusUnprocessableEntity || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Errors) != 1 || response.Errors[0].Message != "a recipient is suppressed in this local environment" {
							t.Fatalf("%s scheduled=%t explicitFalse=%t returned %d: %s", target, scheduled, explicitFalse, w.Code, w.Body.String())
						}
						w = suppressionRequest(f, body, true)
						if w.Code != http.StatusOK || w.Header().Get(mailadapter.ValidatedHeader) != "true" {
							t.Fatalf("%s scheduled=%t validation returned %d: %s", target, scheduled, w.Code, w.Body.String())
						}
					}
				}
			}
			bypassValidation := map[string]any{"bypass_list_management": map[string]any{"enable": true}}
			if w := suppressionRequest(f, suppressionPayload(t, "to", true, bypassValidation), true); w.Code != http.StatusOK || w.Header().Get(mailadapter.ValidatedHeader) != "true" {
				t.Fatalf("validation with enabled bypass returned %d: %s", w.Code, w.Body.String())
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			var callbacks int
			if err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
				t.Fatalf("rejected or validation-only request changed state: %v", err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&callbacks); err != nil || callbacks != 0 {
				t.Fatalf("rejected request created %d callback jobs: %v", callbacks, err)
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				denied := f
				denied.secret = viewer
				if w := suppressionRequest(denied, suppressionPayload(t, "to", false, map[string]any{"bypass_list_management": map[string]any{"enable": true}}), false); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer bypass returned %d", w.Code)
				}
			}
			other := f
			other.environment = f.other
			if mode == "local" {
				_, other.secret, err = storage.IssueServiceToken(context.Background(), f.other, "other", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
			}
			if w := suppressionRequest(other, suppressionPayload(t, "to", false, nil), false); w.Code != http.StatusAccepted {
				t.Fatalf("other environment returned %d: %s", w.Code, w.Body.String())
			}
			if items, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10); err != nil || len(items) != 2 || len(f.messages(t)) != 0 {
				t.Fatalf("environment isolation failed: %v", err)
			}
			settings := map[string]any{"bypass_list_management": map[string]any{"enable": true}}
			if w := suppressionRequest(f, suppressionPayload(t, "to", true, settings), false); w.Code != http.StatusAccepted || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("enabled bypass returned %d: %s", w.Code, w.Body.String())
			}
			queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 1 || len(f.messages(t)) != 1 {
				t.Fatalf("bypass did not capture and queue the mixed request: %v", err)
			}
			if _, err := storage.ChangeEmailSuppressions(actor, f.environment, []string{"blocked@example.test"}, true); err != nil {
				t.Fatal(err)
			}
			if w := suppressionRequest(f, suppressionPayload(t, "to", true, nil), false); w.Code != http.StatusAccepted {
				t.Fatalf("send after removal returned %d: %s", w.Code, w.Body.String())
			}
			queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 2 || len(f.messages(t)) != 2 {
				t.Fatalf("send after removal did not recover: %v", err)
			}
		})
	}
}

func TestJSONSuppressionBypassSettingsValidation(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	for name, settings := range map[string]string{
		"null list":             `{"bypass_list_management":null}`,
		"array list":            `{"bypass_list_management":[]}`,
		"null flag":             `{"bypass_list_management":{"enable":null}}`,
		"string flag":           `{"bypass_list_management":{"enable":"true"}}`,
		"duplicate flag":        `{"bypass_list_management":{"enable":true,"Enable":false}}`,
		"extra flag":            `{"bypass_list_management":{"enable":false,"extra":true}}`,
		"duplicate bypass":      `{"bypass_list_management":{},"Bypass_List_Management":{}}`,
		"narrow spam":           `{"bypass_spam_management":{"enable":true}}`,
		"narrow bounce":         `{"bypass_bounce_management":{"enable":true}}`,
		"narrow unsubscribe":    `{"bypass_unsubscribe_management":{"enable":true}}`,
		"mixed enabled":         `{"bypass_list_management":{"enable":true},"bypass_spam_management":{"enable":true}}`,
		"malformed narrow":      `{"bypass_bounce_management":{"enable":null}}`,
		"sandbox narrow active": `{"sandbox_mode":{"enable":true},"bypass_spam_management":{"enable":true}}`,
	} {
		body := validPayload(t, map[string]any{"mail_settings": json.RawMessage(settings)})
		for _, validate := range []bool{false, true} {
			if w := suppressionRequest(f, body, validate); w.Code != http.StatusBadRequest {
				t.Fatalf("%s validation=%t returned %d: %s", name, validate, w.Code, w.Body.String())
			}
		}
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
		t.Fatalf("invalid bypass settings changed state: %v", err)
	}
	allowed := []string{
		`{"bypass_list_management":{}}`,
		`{"bypass_spam_management":{"enable":false},"bypass_bounce_management":{},"bypass_unsubscribe_management":{"enable":false}}`,
		`{"bypass_list_management":{"enable":true},"bypass_spam_management":{"enable":false}}`,
	}
	for _, settings := range allowed {
		body := validPayload(t, map[string]any{"mail_settings": json.RawMessage(settings)})
		if w := suppressionRequest(f, body, true); w.Code != http.StatusOK {
			t.Fatalf("valid settings %s returned %d: %s", settings, w.Code, w.Body.String())
		}
	}
}

func TestJSONCanonicalRecipientAndStandaloneCompatibility(t *testing.T) {
	for _, mode := range []string{"open", "local", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			identityPolicy(t, f)
			first := map[string]any{
				"to":  []map[string]string{{"email": `"simple"@example.test`}},
				"cc":  []map[string]string{{"email": "QA <copy@example.test>"}},
				"bcc": []map[string]string{{"email": `<blind@example.test>`}},
			}
			settings := map[string]any{"bcc": map[string]any{"enable": true, "email": `"audit"@example.test`}}
			body := validPayload(t, map[string]any{"personalizations": []map[string]any{first}, "mail_settings": settings})
			if w := suppressionRequest(f, body, false); w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
				t.Fatalf("canonical envelope returned %d: %s", w.Code, w.Body.String())
			}
			if mode != "standalone" {
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				for _, address := range []string{"simple@example.test", "copy@example.test", "blind@example.test", "audit@example.test"} {
					var count int
					if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient=?`, address).Scan(&count); err != nil || count != 1 {
						t.Fatalf("canonical callback %s count=%d err=%v", address, count, err)
					}
				}
			} else {
				// Unsupported settings were ignored in standalone mode before this feature.
				body := validPayload(t, map[string]any{"mail_settings": json.RawMessage(`{"bypass_bounce_management":{"enable":"legacy"}}`)})
				if w := suppressionRequest(f, body, false); w.Code != http.StatusAccepted {
					t.Fatalf("standalone legacy setting returned %d: %s", w.Code, w.Body.String())
				}
			}
		})
	}
}

func TestJSONSuppressionRechecksRevocation(t *testing.T) {
	for _, bypass := range []bool{false, true} {
		for _, scheduled := range []bool{false, true} {
			t.Run(fmt.Sprintf("bypass=%t/scheduled=%t", bypass, scheduled), func(t *testing.T) {
				f := newScheduledJSONFixture(t, "local")
				identityPolicy(t, f)
				actor := suppressionActor(f)
				if _, err := storage.ChangeEmailSuppressions(actor, f.environment, []string{"blocked@example.test"}, false); err != nil {
					t.Fatal(err)
				}
				settings := map[string]any{"bypass_list_management": map[string]any{"enable": bypass}}
				body := suppressionPayload(t, "to", scheduled, settings)
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				source := &validationReadHook{reader: strings.NewReader(body), once: func() error {
					_, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, f.tokenID)
					return err
				}}
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", source)
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Authorization", "Bearer "+f.secret)
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
				if w.Code != http.StatusUnauthorized || err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
					t.Fatalf("revoked bypass=%t scheduled=%t returned %d with state: %v", bypass, scheduled, w.Code, err)
				}
			})
		}
	}
}
