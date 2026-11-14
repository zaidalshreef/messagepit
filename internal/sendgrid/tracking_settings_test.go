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
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestJSONTrackingSettingsParser(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{"open_tracking":null}`, `{"click_tracking":[]}`,
		`{"open_tracking":{"enable":null}}`, `{"click_tracking":{"enable":"true"}}`,
		`{"click_tracking":{"enable":true,"Enable":false}}`, `{"click_tracking":{},"CLICK_TRACKING":{}}`,
		`{"open_tracking":{"substitution_tag":"<pixel>"}}`, `{"ganalytics":{}}`, `{"unknown":{}}`,
	} {
		if _, err := parseTrackingSettings(json.RawMessage(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{`{}`, `{"open_tracking":{}}`, `{"click_tracking":{}}`} {
		if result, err := parseTrackingSettings(json.RawMessage(raw)); err != nil || result != nil {
			t.Errorf("empty settings returned %+v %v", result, err)
		}
	}
	tracking, err := parseTrackingSettings(json.RawMessage(`{"open_tracking":{"enable":false},"click_tracking":{"enable":true,"enable_text":false}}`))
	if err != nil || tracking.Opens == nil || *tracking.Opens || tracking.Clicks == nil || !*tracking.Clicks || tracking.TextClicks == nil || *tracking.TextClicks || tracking.Links != "" {
		t.Fatalf("explicit values lost: %+v %v", tracking, err)
	}
	tracking, err = parseTrackingSettings(json.RawMessage(`{"click_tracking":{"enable_text":true}}`))
	if err != nil || tracking.Clicks != nil || tracking.TextClicks == nil || !*tracking.TextClicks || !storage.ValidEmailTracking(tracking) {
		t.Fatalf("partial values lost: %+v %v", tracking, err)
	}
}

func TestJSONTrackingCaptureModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			oldPolicy := config.ScopedEmailCallbackPolicyFile
			config.ScopedEmailCallbackPolicyFile = ""
			t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
			payload := validPayload(t, map[string]any{
				"tracking_settings": json.RawMessage(`{"open_tracking":{"enable":true},"click_tracking":{"enable":false,"enable_text":true}}`),
				"content":           []map[string]string{{"type": "text/html", "value": `<a href="https://example.test/path">Link</a>`}},
			})
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				denied := f
				denied.secret = viewer
				if got := denied.request(payload); got.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", got.Code)
				}
			}
			if got := f.request(payload); got.Code != http.StatusAccepted {
				t.Fatalf("capture returned %d: %s", got.Code, got.Body.String())
			}
			items := f.messages(t)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Tracking == nil || message.Tracking.Opens == nil || !*message.Tracking.Opens || message.Tracking.Clicks == nil || *message.Tracking.Clicks || message.Tracking.TextClicks == nil || !*message.Tracking.TextClicks || message.TrackingUnavailable || strings.TrimSpace(message.HTML) != `<a href="https://example.test/path">Link</a>` {
				t.Fatalf("capture changed or lost settings: %+v %v", message, err)
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("tracking crossed environments")
				}
			}
		})
	}
}

func TestJSONTrackingValidationOnlyAndRecovery(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	config.ScopedEmailCallbackPolicyFile = ""
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	valid := validPayload(t, map[string]any{"tracking_settings": json.RawMessage(`{"open_tracking":{"enable":true}}`)})
	request := func(body string, validate bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Authorization", "Bearer "+f.secret)
		if validate {
			r.Header.Set("X-DevLab-Validate-Only", "true")
		}
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		return w
	}
	if w := request(valid, true); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
		t.Fatalf("validation returned %d", w.Code)
	}
	invalid := validPayload(t, map[string]any{"tracking_settings": json.RawMessage(`{"open_tracking":{"enable":"yes"}}`)})
	if w := request(invalid, true); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid validation returned %d", w.Code)
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("validation created a capture")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TRIGGER fail_tracking_capture BEFORE INSERT ON mailbox BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := request(valid, false); w.Code != http.StatusInternalServerError || len(f.messages(t)) != 0 {
		t.Fatal("storage fault did not roll back")
	}
	if _, err = db.Exec(`DROP TRIGGER fail_tracking_capture`); err != nil {
		t.Fatal(err)
	}
	if w := request(valid, false); w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
		t.Fatal("capture did not recover")
	}
}

func TestJSONTrackingScheduledRestart(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	oldPolicy := config.ScopedEmailCallbackPolicyFile
	config.ScopedEmailCallbackPolicyFile = ""
	t.Cleanup(func() { config.ScopedEmailCallbackPolicyFile = oldPolicy })
	body := validPayload(t, map[string]any{"send_at": time.Now().Add(time.Hour).Unix(), "tracking_settings": json.RawMessage(`{"click_tracking":{"enable":true}}`)})
	response := f.request(body)
	if response.Code != http.StatusAccepted || len(f.messages(t)) != 0 {
		t.Fatalf("schedule failed: %d", response.Code)
	}
	jobs, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(jobs) != 1 {
		t.Fatal("missing scheduled job")
	}
	storage.Close()
	if err = storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		items := f.messages(t)
		if len(items) == 1 {
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Tracking == nil || message.Tracking.Clicks == nil || !*message.Tracking.Clicks || message.Tracking.TextClicks != nil {
				t.Fatal("scheduled settings were lost")
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(fmt.Sprintf("scheduled capture did not run before %s", deadline))
}
