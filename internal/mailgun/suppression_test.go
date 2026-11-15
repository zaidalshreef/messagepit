package mailgun

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

func suppressionFields(format string, personalized bool) []testField {
	var fields []testField
	if format == "multipart" {
		fields = []testField{
			textField("from", "sender@example.test"), textField("to", "good@example.test,block@example.test"),
			textField("subject", "Synthetic"), textField("text", "Body"),
		}
	} else {
		toHeader := "good@example.test"
		if personalized {
			toHeader = "%recipient%"
		}
		raw := "From: sender@example.test\r\nTo: " + toHeader + "\r\nSubject: Synthetic\r\n\r\nBody"
		fields = []testField{textField("to", "good@example.test,block@example.test"), {name: "message", data: []byte(raw)}}
	}
	if personalized {
		fields = append(fields, textField("recipient-variables", `{"good@example.test":{},"block@example.test":{}}`))
	}
	return fields
}

func requestSuppressionTest(t *testing.T, h *templateHarness, format string, fields []testField, environment, secret string, validate bool) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := testMultipart(t, fields)
	path := "/v3/example.test/messages"
	if format == "mime" {
		path += ".mime"
	}
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	if secret != "" {
		r.SetBasicAuth("api", secret)
	}
	if validate {
		r.Header.Set(mailadapter.ValidationOnlyHeader, "true")
	}
	w := httptest.NewRecorder()
	if format == "mime" {
		CreateMIMEMessage(w, r)
	} else {
		CreateMessage(w, r)
	}
	return w
}

func TestScopedSuppressionMultipartAndMIME(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			policy := `{"targets":[{"environment_id":"` + h.env + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
			config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "email-callback-policy.json")
			if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
				t.Fatal(err)
			}
			if changes, err := storage.ChangeEmailSuppressions(h.actor, h.env, []string{"block@example.test"}, false); err != nil || len(changes) != 1 || !changes[0].Valid {
				t.Fatalf("create suppression: %v", err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			due := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
			var variants []struct {
				format       string
				personalized bool
			}
			for _, format := range []string{"multipart", "mime"} {
				for _, personalized := range []bool{false, true} {
					variants = append(variants, struct {
						format       string
						personalized bool
					}{format, personalized})
				}
			}
			for _, variant := range variants {
				fields := suppressionFields(variant.format, variant.personalized)
				for _, scheduled := range []bool{false, true} {
					input := append([]testField(nil), fields...)
					if scheduled {
						input = append(input, textField("o:deliverytime", due.Format(time.RFC1123Z)))
					}
					w := requestSuppressionTest(t, h, variant.format, input, h.env, h.writer, false)
					var response map[string]string
					if w.Code != http.StatusUnprocessableEntity || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || w.Header().Get("X-MIM-DevLab-Scheduled-ID") != "" || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["message"] != "a recipient is suppressed in this local environment" {
						t.Fatalf("%s personalized=%t scheduled=%t returned %d: %s", variant.format, variant.personalized, scheduled, w.Code, w.Body.String())
					}
					w = requestSuppressionTest(t, h, variant.format, input, h.env, h.writer, true)
					if w.Code != http.StatusOK || w.Header().Get(mailadapter.ValidatedHeader) != "true" || w.Header().Get("X-MIM-DevLab-Scheduled-ID") != "" {
						t.Fatalf("%s personalized=%t scheduled=%t validation returned %d: %s", variant.format, variant.personalized, scheduled, w.Code, w.Body.String())
					}
				}
			}
			for _, name := range []string{"cc", "bcc"} {
				fields := []testField{textField("from", "sender@example.test"), textField("to", "good@example.test"), textField(name, "block@EXAMPLE.test"), textField("subject", "Synthetic"), textField("text", "Body")}
				if w := requestSuppressionTest(t, h, "multipart", fields, h.env, h.writer, false); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("suppressed %s returned %d: %s", name, w.Code, w.Body.String())
				}
			}
			queued, err := storage.ListScheduledEmails(context.Background(), h.env)
			if err != nil || len(queued) != 0 || len(h.captures()) != 0 {
				t.Fatalf("rejected or validation-only submissions changed state: %v", err)
			}
			var callbacks int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&callbacks); err != nil || callbacks != 0 {
				t.Fatalf("rejected or validation-only submissions created %d callbacks: %v", callbacks, err)
			}
			if mode == "local" {
				if w := requestSuppressionTest(t, h, "multipart", suppressionFields("multipart", false), h.env, h.viewer, false); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer request returned %d", w.Code)
				}
			}
			otherSecret := ""
			if mode == "local" {
				otherSecret = h.otherWriter
			}
			if w := requestSuppressionTest(t, h, "mime", suppressionFields("mime", false), h.other, otherSecret, false); w.Code != http.StatusOK {
				t.Fatalf("other environment returned %d: %s", w.Code, w.Body.String())
			}
			if other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10); err != nil || len(other) != 1 || len(h.captures()) != 0 {
				t.Fatalf("environment isolation failed: %v", err)
			}
			if _, err := storage.ChangeEmailSuppressions(h.actor, h.env, []string{"block@example.test"}, true); err != nil {
				t.Fatal(err)
			}
			for _, variant := range variants {
				fields := suppressionFields(variant.format, variant.personalized)
				if w := requestSuppressionTest(t, h, variant.format, fields, h.env, h.writer, false); w.Code != http.StatusOK {
					t.Fatalf("%s personalized=%t did not recover: %d: %s", variant.format, variant.personalized, w.Code, w.Body.String())
				}
				scheduled := append(append([]testField(nil), fields...), textField("o:deliverytime", due.Format(time.RFC1123Z)))
				if w := requestSuppressionTest(t, h, variant.format, scheduled, h.env, h.writer, false); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" {
					t.Fatalf("%s personalized=%t schedule did not recover: %d: %s", variant.format, variant.personalized, w.Code, w.Body.String())
				}
			}
			queued, err = storage.ListScheduledEmails(context.Background(), h.env)
			if err != nil || len(queued) != 4 || len(h.captures()) != 6 {
				t.Fatalf("recovered submissions have %d queued and %d captured: %v", len(queued), len(h.captures()), err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE EnvironmentID=?`, h.env).Scan(&callbacks); err != nil || callbacks != 8 {
				t.Fatalf("recovered submissions created %d callbacks, expected 8: %v", callbacks, err)
			}
		})
	}
}

func TestStandaloneSuppressionsDoNotChangeMultipartOrMIME(t *testing.T) {
	for _, format := range []string{"multipart", "mime"} {
		t.Run(format, func(t *testing.T) {
			h := newTemplateHarness(t, "standalone")
			fields := suppressionFields(format, false)
			if w := requestSuppressionTest(t, h, format, fields, "", h.writer, false); w.Code != http.StatusOK || storage.CountTotal() != 1 {
				t.Fatalf("standalone capture returned %d: %s", w.Code, w.Body.String())
			}
			due := time.Now().UTC().Add(time.Hour).Format(time.RFC1123Z)
			scheduled := append(append([]testField(nil), fields...), textField("o:deliverytime", due))
			if w := requestSuppressionTest(t, h, format, scheduled, "", h.writer, false); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" {
				t.Fatalf("standalone schedule returned %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestMIMESuppressionsUseSubmittedEnvelope(t *testing.T) {
	h := newTemplateHarness(t, "open")
	if _, err := storage.ChangeEmailSuppressions(h.actor, h.env, []string{"header-only@example.test"}, false); err != nil {
		t.Fatal(err)
	}
	for _, personalized := range []bool{false, true} {
		toHeader := "good@example.test"
		if personalized {
			toHeader = "%recipient%"
		}
		raw := "From: sender@example.test\r\nTo: " + toHeader + "\r\nCc: header-only@example.test\r\nSubject: Synthetic\r\n\r\nBody"
		fields := []testField{textField("to", "good@example.test"), {name: "message", data: []byte(raw)}}
		if personalized {
			fields = append(fields, textField("recipient-variables", `{"good@example.test":{}}`))
		}
		if w := requestSuppressionTest(t, h, "mime", fields, h.env, "", false); w.Code != http.StatusOK {
			t.Fatalf("header-only recipient, personalized=%t, returned %d: %s", personalized, w.Code, w.Body.String())
		}
	}
	if got := len(h.captures()); got != 2 {
		t.Fatalf("expected two accepted captures, got %d", got)
	}
}
