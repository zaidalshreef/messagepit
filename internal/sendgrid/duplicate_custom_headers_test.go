package sendgrid

import (
	"context"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestDuplicateCustomHeadersAreRejectedBeforeCapture(t *testing.T) {
	const rootHeaders = `"headers":{"X-Trace":"global","X-Shared":"common"}`
	const second = `{"to":[{"email":"second@example.test"}]}`
	const base = `{"from":{"email":"sender@example.test"},"subject":"Synthetic",` + rootHeaders + `,"personalizations":[{"to":[{"email":"first@example.test"}],"headers":{"x-trace":"personalized"}},` + second + `],"content":[{"type":"text/plain","value":"Synthetic"}]}`
	mutate := func(old, replacement string) string { return strings.Replace(base, old, replacement, 1) }
	cases := map[string]string{
		"root duplicate":        mutate(rootHeaders, `"headers":{"X-Trace":"first","X-Trace":"override"}`),
		"escaped duplicate":     mutate(rootHeaders, `"headers":{"X-Trace":"first","X-\u0054race":"override"}`),
		"overwritten null":      mutate(rootHeaders, `"headers":{"X-Trace":null,"X-Trace":"override"}`),
		"later personalization": mutate(second, `{"to":[{"email":"second@example.test"}],"headers":{"X-Trace":"first","X-Trace":"override"}}`),
	}
	cases["scheduled duplicate"] = strings.Replace(cases["later personalization"], `"subject":`, `"send_at":`+strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+`,"subject":`, 1)
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			for name, payload := range cases {
				t.Run(name, func(t *testing.T) {
					before := len(f.messages(t))
					queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil {
						t.Fatal(err)
					}
					w := f.request(payload)
					if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "override") {
						t.Errorf("duplicate header request returned %d", w.Code)
					}
					if got := len(f.messages(t)); got != before {
						t.Errorf("duplicate header request created %d capture(s)", got-before)
					}
					after, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil || len(after) != len(queued) {
						t.Errorf("duplicate header request changed the scheduled queue: %v", err)
					}
				})
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				unauthorized := f
				unauthorized.secret = viewer
				if w := unauthorized.request(cases["root duplicate"]); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
			}
			before := len(f.messages(t))
			validBase := strings.Replace(base, `"subject":"Synthetic"`, `"subject":"Valid retry"`, 1)
			if w := f.request(validBase); w.Code != http.StatusAccepted {
				t.Fatalf("valid override returned %d", w.Code)
			}
			messages := f.messages(t)
			if len(messages) != before+2 {
				t.Fatal("valid retry did not capture both recipients")
			}
			seen := map[string]string{}
			for _, item := range messages {
				if item.Subject != "Valid retry" {
					continue
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				message, err := mail.ReadMessage(strings.NewReader(string(raw)))
				if err != nil {
					t.Fatal(err)
				}
				if message.Header.Get("X-Shared") == "common" && len(item.To) == 1 {
					seen[item.To[0].Address] = message.Header.Get("X-Trace")
				}
			}
			if seen["first@example.test"] != "personalized" || seen["second@example.test"] != "global" {
				t.Fatal("message and personalization header precedence changed")
			}
			nullHeaders := mutate(rootHeaders, `"headers":null`)
			if w := f.request(nullHeaders); w.Code != http.StatusAccepted || len(f.messages(t)) != before+4 {
				t.Fatal("previously accepted null header object no longer captures")
			}
			if f.other != "" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("captures crossed the environment boundary")
				}
			}
		})
	}
}
