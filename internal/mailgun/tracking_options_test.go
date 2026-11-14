package mailgun

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestParseMultipartTrackingOptions(t *testing.T) {
	for _, tc := range []struct {
		fields map[string][]string
		global string
		opens  string
		links  string
		valid  bool
	}{
		{nil, "", "", "", true},
		{map[string][]string{"o:tracking": {"yes"}, "o:tracking-opens": {"false"}, "o:tracking-clicks": {"htmlonly"}}, "enabled", "false", "html-only", true},
		{map[string][]string{"o:tracking": {"false"}, "o:tracking-opens": {"true"}, "o:tracking-clicks": {"yes"}}, "disabled", "true", "html-and-text", true},
		{map[string][]string{"o:tracking": {"htmlonly"}, "o:tracking-clicks": {"no"}}, "html-only", "", "none", true},
		{map[string][]string{"o:tracking": {"yes", "no"}}, "", "", "", false},
		{map[string][]string{"o:tracking-opens": {"htmlonly"}}, "", "", "", false},
		{map[string][]string{"o:tracking-clicks": {""}}, "", "", "", false},
	} {
		global, opens, links, err := parseTrackingOptions(tc.fields)
		if (err == nil) != tc.valid {
			t.Fatalf("validity mismatch for %v: %v", tc.fields, err)
		}
		if err != nil {
			continue
		}
		gotOpens := ""
		if opens != nil {
			if *opens {
				gotOpens = "true"
			} else {
				gotOpens = "false"
			}
		}
		if global != tc.global || gotOpens != tc.opens || links != tc.links {
			t.Fatalf("settings mismatch for %v", tc.fields)
		}
	}
}

func TestMultipartTrackingGlobalDefaults(t *testing.T) {
	enabled, disabled := true, false
	for _, tc := range []struct {
		input, global, links string
		opens                *bool
	}{
		{"yes", "enabled", "html-and-text", &enabled},
		{"no", "disabled", "none", &disabled},
		{"htmlonly", "html-only", "html-only", nil},
	} {
		tracking, err := CaptureTrackingOptions(map[string][]string{"o:tracking": {tc.input}})
		if err != nil || tracking == nil || tracking.Global != tc.global || tracking.Links != tc.links || !storage.ValidEmailTracking(tracking) ||
			(tc.opens == nil) != (tracking.Opens == nil) || tc.opens != nil && *tc.opens != *tracking.Opens {
			t.Fatalf("global tracking %q produced invalid settings", tc.input)
		}
	}
	tracking, err := CaptureTrackingOptions(nil)
	if err != nil || tracking != nil {
		t.Fatal("omitted tracking options became explicit")
	}
	if storage.ValidEmailTracking(&storage.EmailTracking{Global: "unexpected", Links: "none"}) {
		t.Fatal("unknown global setting was accepted")
	}
}

func TestMultipartTrackingOptionsUseSharedCaptureSettings(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			request := func(format string, options []testField, secret string) *httptest.ResponseRecorder {
				t.Helper()
				fields := []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Synthetic"), textField("text", "Original body")}
				if format == "mime" {
					fields = []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nOriginal body")}}
				}
				body, contentType := testMultipart(t, append(fields, options...))
				r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", contentType)
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", h.env)
				}
				if secret != "" {
					r.SetBasicAuth("api", secret)
				}
				w := httptest.NewRecorder()
				if format == "mime" {
					CreateMIMEMessage(w, r)
				} else {
					CreateMessage(w, r)
				}
				return w
			}
			options := []testField{textField("o:tracking", "yes"), textField("o:tracking-opens", "no"), textField("o:tracking-clicks", "htmlonly")}
			for _, format := range []string{"multipart", "mime"} {
				if w := request(format, options, h.writer); w.Code != http.StatusOK {
					t.Fatalf("%s tracking request returned %d: %s", format, w.Code, w.Body.String())
				}
				for _, invalid := range [][]testField{
					{textField("o:tracking", "maybe")},
					{textField("o:tracking-opens", "htmlonly")},
					{textField("o:tracking-clicks", "invalid")},
					{textField("o:tracking-opens", "yes"), textField("o:tracking-opens", "no")},
					{{name: "o:tracking", filename: "option.txt", data: []byte("yes")}},
				} {
					if w := request(format, invalid, h.writer); w.Code != http.StatusBadRequest {
						t.Fatalf("invalid %s tracking option returned %d", format, w.Code)
					}
				}
				if mode == "local" && request(format, options, h.viewer).Code != http.StatusUnauthorized {
					t.Fatal("viewer credential captured tracking settings")
				}
			}
			if w := request("multipart", nil, h.writer); w.Code != http.StatusOK {
				t.Fatalf("ordinary capture returned %d", w.Code)
			}
			var items []storage.MessageSummary
			var err error
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(h.env, 0, 0, 10)
			}
			if err != nil || len(items) != 3 {
				t.Fatalf("expected three captures, got %d: %v", len(items), err)
			}
			var tracked, unspecified int
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if message.Tracking == nil {
					unspecified++
					continue
				}
				tracked++
				encoded, err := json.Marshal(message)
				var actual struct {
					Tracking struct {
						Global string `json:"global"`
						Opens  *bool  `json:"opens"`
						Links  string `json:"links"`
					}
				}
				if err != nil || json.Unmarshal(encoded, &actual) != nil || actual.Tracking.Global != "enabled" || actual.Tracking.Opens == nil || *actual.Tracking.Opens || actual.Tracking.Links != "html-only" || !strings.Contains(message.Text, "Original body") {
					t.Fatal("requested tracking settings or email content were not preserved")
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || bytes.Contains(raw, []byte("o:tracking")) {
					t.Fatal("tracking options changed the captured MIME")
				}
			}
			if tracked != 2 || unspecified != 1 {
				t.Fatal("explicit and omitted settings were not kept separate")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("tracking capture crossed environments")
				}
			}
		})
	}
}

func TestMultipartTrackingSurvivesPersonalizationAndScheduling(t *testing.T) {
	h := newTemplateHarness(t, "open")
	variables := `{"first@example.test":{"name":"First"},"second@example.test":{"name":"Second"}}`
	options := []testField{textField("o:tracking", "false"), textField("o:tracking-opens", "true"), textField("o:tracking-clicks", "no")}
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Welcome %recipient.name%\r\n\r\nHello %recipient.name%"
	mimeFields := append([]testField{textField("to", "first@example.test, second@example.test"), {name: "message", data: []byte(raw)}, textField("recipient-variables", variables)}, options...)
	body, contentType := testMultipart(t, mimeFields)
	r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages.mime", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("X-DevLab-Environment", h.env)
	w := httptest.NewRecorder()
	CreateMIMEMessage(w, r)
	if w.Code != http.StatusOK || len(h.captures()) != 2 {
		t.Fatalf("personalized MIME request returned %d", w.Code)
	}
	due := time.Now().UTC().Add(3 * time.Second).Truncate(time.Second)
	fields := []testField{textField("from", "sender@example.test"), textField("to", "first@example.test, second@example.test"),
		textField("subject", "Welcome %recipient.name%"), textField("text", "Hello %recipient.name%"),
		textField("recipient-variables", variables), textField("o:deliverytime", due.Format(time.RFC1123Z))}
	if w := h.request(append(fields, options...), h.env, ""); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Scheduled-ID") == "" {
		t.Fatalf("scheduled request returned %d", w.Code)
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), h.env)
	if err != nil || len(queued) != 1 {
		t.Fatal("scheduled tracking request did not survive restart")
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(8 * time.Second)
	var items []storage.MessageSummary
	for time.Now().Before(deadline) {
		items = h.captures()
		if len(items) == 4 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(items) != 4 {
		t.Fatalf("expected four personalized captures after schedule, got %d", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.Tracking == nil || message.Tracking.Global != "disabled" ||
			message.Tracking.Opens == nil || !*message.Tracking.Opens || message.Tracking.Links != "none" || !strings.Contains(message.Text, "Hello ") {
			t.Fatal("personalized or scheduled tracking settings were lost")
		}
	}
}
