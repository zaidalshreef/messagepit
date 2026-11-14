package sendgrid

import (
	"context"
	"database/sql"
	"fmt"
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
)

const bccSettingsBody = `{"from":{"email":"sender@example.test"},"subject":"Synthetic","content":[{"type":"text/plain","value":"Original body"}],"personalizations":[{"to":[{"email":"first@example.test"},{"email":"second@example.test"}],"bcc":[{"email":"existing@example.test"}]},{"to":[{"email":"third@example.test"}]}],"mail_settings":{"bcc":{"enable":true,"email":"audit@example.test"}}}`

func TestMailSettingsBCCUsesFirstPersonalization(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			oldSigning, oldKey, oldDelay := config.EmailWebhookSigningKey, config.EmailWebhookPrivateKey(), config.EmailWebhookEventDelay
			t.Cleanup(func() {
				config.ScopedEmailCallbackPolicyFile = oldPolicy
				config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = oldSigning, oldDelay
				config.SetEmailWebhookPrivateKey(oldKey)
			})
			config.ScopedEmailCallbackPolicyFile, config.EmailWebhookSigningKey, config.EmailWebhookEventDelay = "", "", 0
			config.SetEmailWebhookPrivateKey(nil)
			if mode != "standalone" {
				policy := fmt.Sprintf(`{"targets":[{"environment_id":%q,"url":"http://127.0.0.1:19081/events","allowed_ips":["127.0.0.1/32"]}]}`, f.environment)
				config.ScopedEmailCallbackPolicyFile = filepath.Join(t.TempDir(), "policy.json")
				if err := os.WriteFile(config.ScopedEmailCallbackPolicyFile, []byte(policy), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if w := f.request(bccSettingsBody); w.Code != http.StatusAccepted {
				t.Fatalf("mail setting returned %d: %s", w.Code, w.Body.String())
			}
			items := f.messages(t)
			if len(items) != 3 {
				t.Fatalf("got %d captures, want 3", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("captured message was unreadable")
				}
				seen := map[string]bool{}
				for _, address := range message.Bcc {
					seen[address.Address] = true
				}
				if message.To[0].Address == "third@example.test" {
					if len(seen) != 0 {
						t.Fatal("global blind copy affected a later personalization")
					}
				} else if len(seen) != 2 || !seen["audit@example.test"] || !seen["existing@example.test"] {
					t.Fatal("first personalization lost blind-copy metadata")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || strings.Contains(strings.ToLower(string(raw)), "bcc:") || strings.Contains(string(raw), "audit@example.test") || strings.Contains(string(raw), "existing@example.test") {
					t.Fatal("raw MIME exposed a blind recipient")
				}
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("capture crossed environments")
				}
				database, err := sql.Open("sqlite", config.Database)
				if err != nil {
					t.Fatal(err)
				}
				defer database.Close()
				var auditJobs int
				if err := database.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient = ?`, "audit@example.test").Scan(&auditJobs); err != nil || auditJobs != 1 {
					t.Fatalf("blind copy generated %d event sequences: %v", auditJobs, err)
				}
			}
		})
	}
}

func TestMailSettingsBCCValidationAndRecovery(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	for _, setting := range []string{
		`null`, `[]`, `{"enable":null}`, `{"enable":"true"}`, `{"enable":true}`, `{"enable":true,"email":null}`,
		`{"enable":true,"email":"invalid"}`, `{"enable":true,"email":"Bad <audit@example.test>"}`,
		`{"enable":true,"email":"first@example.test"}`, `{"enable":true,"email":"existing@example.test"}`,
		`{"enable":true,"email":"bad\ud800@example.test"}`,
		`{"enable":true,"email":"audit@example.test","Email":"other@example.test"}`,
		`{"enable":true,"email":"audit@example.test","unexpected":true}`,
	} {
		body := strings.Replace(bccSettingsBody, `{"enable":true,"email":"audit@example.test"}`, setting, 1)
		if w := f.request(body); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid blind-copy setting returned %d", w.Code)
		}
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("invalid setting stored a capture")
	}
	disabled := strings.Replace(bccSettingsBody, `"enable":true`, `"enable":false`, 1)
	if w := f.request(disabled); w.Code != http.StatusAccepted {
		t.Fatalf("disabled setting returned %d", w.Code)
	}
	for _, item := range f.messages(t) {
		message, err := storage.ReadMessage(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, bcc := range message.Bcc {
			if bcc.Address == "audit@example.test" {
				t.Fatal("disabled setting added blind-copy metadata")
			}
		}
	}
	_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	denied := f
	denied.secret = viewer
	if w := denied.request(bccSettingsBody); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer request returned %d", w.Code)
	}
	if err := storage.RevokeServiceToken(context.Background(), f.environment, f.tokenID); err != nil {
		t.Fatal(err)
	}
	if w := f.request(bccSettingsBody); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token returned %d", w.Code)
	}
}

func TestMailSettingsBCCCountsTowardRecipientLimit(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	addresses := make([]string, maxRecipients)
	for i := range addresses {
		addresses[i] = fmt.Sprintf(`{"email":"recipient%d@example.test"}`, i)
	}
	body := fmt.Sprintf(`{"from":{"email":"sender@example.test"},"subject":"Synthetic","content":[{"type":"text/plain","value":"body"}],"personalizations":[{"to":[%s]}],"mail_settings":{"bcc":{"enable":true,"email":"audit@example.test"}}}`, strings.Join(addresses, ","))
	if w := f.request(body); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too many recipients") || len(f.messages(t)) != 0 {
		t.Fatalf("recipient cap was not enforced: %d", w.Code)
	}
}

func TestMailSettingsBCCScheduledCapture(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	due := time.Now().UTC().Add(3 * time.Second).Unix()
	body := strings.Replace(bccSettingsBody, `"subject":"Synthetic"`, fmt.Sprintf(`"send_at":%d,"subject":"Synthetic"`, due), 1)
	if w := f.request(body); w.Code != http.StatusAccepted {
		t.Fatalf("scheduled request returned %d", w.Code)
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("scheduled capture ran immediately")
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	var items []storage.MessageSummary
	for time.Now().Before(deadline) {
		items = f.messages(t)
		if len(items) == 3 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(items) != 3 {
		t.Fatalf("scheduled capture produced %d messages", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("scheduled message could not be read")
		}
		found := false
		for _, bcc := range message.Bcc {
			found = found || bcc.Address == "audit@example.test"
		}
		if found != (message.To[0].Address != "third@example.test") {
			t.Fatal("scheduled message lost first-personalization blind copy")
		}
	}
}

func TestMailSettingsBCCValidationOnlyDoesNotCapture(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	request := func(body string, header bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Authorization", "Bearer "+f.secret)
		if header {
			r.Header.Set("X-DevLab-Validate-Only", "true")
		}
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		return w
	}
	withSandbox := strings.Replace(bccSettingsBody, `"mail_settings":{`, `"mail_settings":{"sandbox_mode":{"enable":true},`, 1)
	for _, body := range []string{bccSettingsBody, withSandbox} {
		if w := request(body, body == bccSettingsBody); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
			t.Fatalf("validation-only request returned %d: %s", w.Code, w.Body.String())
		}
		invalid := strings.Replace(body, `"audit@example.test"`, `"invalid"`, 1)
		if w := request(invalid, body == bccSettingsBody); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid validation-only recipient returned %d", w.Code)
		}
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("validation-only request stored messages")
	}
}

func TestMailSettingsBCCStorageFailureRollsBackAndRetries(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	config.ScopedEmailCallbackPolicyFile = ""
	database, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`CREATE TRIGGER fail_second_bcc_capture BEFORE INSERT ON mailbox WHEN (SELECT COUNT(*) FROM mailbox) >= 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := f.request(bccSettingsBody); w.Code != http.StatusInternalServerError || len(f.messages(t)) != 0 {
		t.Fatalf("storage failure was not atomic: %d", w.Code)
	}
	if _, err := database.Exec(`DROP TRIGGER fail_second_bcc_capture`); err != nil {
		t.Fatal(err)
	}
	if w := f.request(bccSettingsBody); w.Code != http.StatusAccepted || len(f.messages(t)) != 3 {
		t.Fatalf("capture did not recover: %d", w.Code)
	}
}
