package mailgun

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestQuotedLocalPartCallbackDesired(t *testing.T) {
	h := newTemplateHarness(t, "open")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	policy := filepath.Join(t.TempDir(), "policy.json")
	content := `{"targets":[{"environment_id":"` + h.env + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
	if err := os.WriteFile(policy, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = policy
	fields := []testField{textField("from", "sender@example.test"), textField("to", `"User@tag"@example.test`), textField("subject", "Synthetic"), textField("text", "Body")}
	w := h.request(fields, h.env, h.writer)
	if w.Code != http.StatusOK || len(batchCaptures(t, h)) != 1 {
		t.Fatalf("valid quoted address should be captured with callback enabled: status=%d captures=%d", w.Code, len(batchCaptures(t, h)))
	}
}

func TestQuotedCallbackMultipartAndMIME(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		for _, format := range []string{"multipart", "personalized", "mime"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				h := newTemplateHarness(t, mode)
				if mode != "standalone" {
					old := config.ScopedEmailCallbackPolicyFile
					t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = old })
					path := filepath.Join(t.TempDir(), "policy.json")
					policy := `{"targets":[{"environment_id":"` + h.env + `","url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`
					if err := os.WriteFile(path, []byte(policy), 0600); err != nil {
						t.Fatal(err)
					}
					config.ScopedEmailCallbackPolicyFile = path
				}
				var w *httptest.ResponseRecorder
				if format == "mime" {
					fields := []testField{textField("to", `"User@tag"@example.test, "Blind Name"@example.test`), {name: "message", data: []byte("From: sender@example.test\r\nTo: \"User@tag\"@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
					w = requestPersonalizedMIME(t, h, fields, h.env, h.writer)
				} else {
					fields := []testField{textField("from", "sender@example.test"), textField("to", `"User@tag"@example.test`), textField("bcc", `"Blind Name"@example.test`), textField("subject", "Synthetic"), textField("text", "Body")}
					if format == "personalized" {
						fields = append(fields, textField("recipient-variables", `{"\"User@tag\"@example.test":{}}`))
					}
					w = h.request(fields, h.env, h.writer)
				}
				if w.Code != http.StatusOK || len(batchCaptures(t, h)) != 1 {
					t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
				}
				if mode == "standalone" {
					return
				}
				db, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient IN (?, ?)`, `"User@tag"@example.test`, `"Blind Name"@example.test`).Scan(&count); err != nil || count != 2 {
					t.Fatalf("jobs=%d err=%v", count, err)
				}
			})
		}
	}
}
