package sendgrid

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestNestedTypedFieldsRejectAmbiguousDuplicates(t *testing.T) {
	const sender = `"from":{"email":"sender@example.test"}`
	const second = `{"to":[{"email":"second@example.test"}]}`
	const content = `"content":[{"type":"text/plain","value":"Synthetic"}]`
	const base = `{` + sender + `,"subject":"Synthetic","personalizations":[{"to":[{"email":"first@example.test"}]},` + second + `],` + content + `}`
	mutate := func(old, replacement string) string { return strings.Replace(base, old, replacement, 1) }
	cases := map[string]string{
		"sender":              mutate(sender, `"from":{"email":"sender@example.test","EMAIL":"other@example.test"}`),
		"reply to":            mutate(content, `"reply_to":{"email":"reply@example.test","EMAIL":"other@example.test"},`+content),
		"reply to list":       mutate(content, `"reply_to_list":[{"email":"reply@example.test","EMAIL":"other@example.test"}],`+content),
		"personalized sender": mutate(second, `{"to":[{"email":"second@example.test"}],"from":{"email":"sender@example.test","EMAIL":"other@example.test"}}`),
		"to":                  mutate(second, `{"to":[{"email":"second@example.test","EMAIL":"other@example.test"}]}`),
		"cc":                  mutate(second, `{"to":[{"email":"second@example.test"}],"cc":[{"email":"copy@example.test","EMAIL":"other@example.test"}]}`),
		"bcc":                 mutate(second, `{"to":[{"email":"second@example.test"}],"bcc":[{"email":"copy@example.test","EMAIL":"other@example.test"}]}`),
		"content":             mutate(content, `"content":[{"type":"text/plain","value":"Synthetic","VALUE":"override"}]`),
		"attachment":          mutate(content, content+`,"attachments":[{"filename":"test.txt","content":"dGVzdA==","disposition":"attachment","diſposition":"inline"}]`),
	}
	cases["scheduled recipient"] = strings.Replace(cases["to"], `"subject":`, `"send_at":`+strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+`,"subject":`, 1)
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
						t.Errorf("ambiguous request returned %d", w.Code)
					}
					if got := len(f.messages(t)); got != before {
						t.Errorf("ambiguous request created %d capture(s)", got-before)
					}
					after, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil || len(after) != len(queued) {
						t.Errorf("ambiguous request changed scheduled queue: %v", err)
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
				if w := unauthorized.request(cases["to"]); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
			}
			before := len(f.messages(t))
			valid := strings.Replace(base, content, `"custom_args":{"σ":"one","ς":"two","key":"one","KEY":"two"},`+content+`,"attachments":[{"filename":"تقرير.txt","content":"dGVzdA==","content_id":"logo","contentId":"logo"}]`, 1)
			if w := f.request(valid); w.Code != http.StatusAccepted {
				t.Fatalf("valid request after rejection returned %d", w.Code)
			}
			items := f.messages(t)
			if len(items) != before+2 {
				t.Fatal("valid retry did not capture both personalizations")
			}
			var found int
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if message.CaptureMetadata["σ"] == "one" && message.CaptureMetadata["ς"] == "two" && message.CaptureMetadata["key"] == "one" && message.CaptureMetadata["KEY"] == "two" && len(message.Attachments) == 1 && message.Attachments[0].FileName == "تقرير.txt" {
					found++
				}
			}
			if found != 2 {
				t.Fatal("valid case-sensitive metadata or Unicode attachment changed")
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
