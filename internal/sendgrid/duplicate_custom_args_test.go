package sendgrid

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestDuplicateCustomArgumentsAreRejectedBeforeCapture(t *testing.T) {
	const rootArgs = `"custom_args":{"shared":"global","key":"lower","KEY":"upper","σ":"sigma","ς":"final","café":"composed","cafe\u0301":"decomposed"}`
	const second = `{"to":[{"email":"second@example.test"}]}`
	const base = `{"from":{"email":"sender@example.test"},"subject":"Synthetic",` + rootArgs + `,"personalizations":[{"to":[{"email":"first@example.test"}],"custom_args":{"shared":"personalized","Key":"mixed"}},` + second + `],"content":[{"type":"text/plain","value":"Synthetic"}]}`
	mutate := func(old, replacement string) string { return strings.Replace(base, old, replacement, 1) }
	due := time.Now().Add(time.Hour).Unix()
	cases := []struct{ name, payload string }{
		{"root duplicate", mutate(rootArgs, `"custom_args":{"key":"first","key":"override"}`)},
		{"root escaped duplicate", mutate(rootArgs, `"custom_args":{"key":"first","\u006bey":"override"}`)},
		{"overwritten null", mutate(rootArgs, `"custom_args":{"key":null,"key":"override"}`)},
		{"later personalization", mutate(second, `{"to":[{"email":"second@example.test"}],"custom_args":{"key":"first","key":"override"}}`)},
		{"escaped personalization", mutate(second, `{"to":[{"email":"second@example.test"}],"custom_args":{"key":"first","\u006bey":"override"}}`)},
		{"scheduled root duplicate", strings.Replace(mutate(rootArgs, `"custom_args":{"key":"first","key":"override"}`), `"subject":`, fmt.Sprintf(`"send_at":%d,"subject":`, due), 1)},
		{"mixed schedule duplicate", mutate(second, fmt.Sprintf(`{"to":[{"email":"second@example.test"}],"send_at":%d,"custom_args":{"key":"first","key":"override"}}`, due))},
	}
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					before := len(f.messages(t))
					queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil {
						t.Fatal(err)
					}
					w := f.request(tc.payload)
					if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "override") {
						t.Errorf("duplicate arguments returned %d", w.Code)
					}
					messages := f.messages(t)
					if len(messages) != before {
						for _, message := range messages {
							if detail, err := storage.ReadMessage(message.ID); err == nil && detail.CaptureMetadata["key"] == "override" {
								t.Error("duplicate argument silently replaced the original value")
								break
							}
						}
						t.Errorf("duplicate arguments created %d capture(s)", len(messages)-before)
					}
					after, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil || len(after) != len(queued) {
						t.Errorf("duplicate arguments changed the queue: %v", err)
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
				if w := unauthorized.request(cases[0].payload); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
			}
			before := len(f.messages(t))
			if w := f.request(base); w.Code != http.StatusAccepted {
				t.Fatalf("valid request after rejection returned %d", w.Code)
			}
			messages := f.messages(t)
			if len(messages) != before+2 {
				t.Fatal("valid retry did not capture both recipients")
			}
			seen := map[string]bool{}
			for _, message := range messages {
				detail, err := storage.ReadMessage(message.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatal("valid metadata capture could not be read")
				}
				args := detail.CaptureMetadata
				if args["key"] != "lower" || args["KEY"] != "upper" || args["σ"] != "sigma" || args["ς"] != "final" || args["café"] != "composed" || args["cafe\u0301"] != "decomposed" {
					t.Fatal("case-sensitive or Unicode arguments changed")
				}
				switch message.To[0].Address {
				case "first@example.test":
					seen["first"] = args["shared"] == "personalized" && args["Key"] == "mixed"
				case "second@example.test":
					seen["second"] = args["shared"] == "global"
				}
			}
			if !seen["first"] || !seen["second"] {
				t.Fatal("personalization argument precedence changed")
			}
			nullArgs := strings.Replace(mutate(rootArgs, `"custom_args":null`), `"custom_args":{"shared":"personalized","Key":"mixed"}`, `"custom_args":null`, 1)
			if w := f.request(nullArgs); w.Code != http.StatusAccepted {
				t.Fatal("previously accepted null arguments no longer capture")
			}
			if w := f.request(mutate(rootArgs, `"custom_args":{"empty":null}`)); w.Code != http.StatusAccepted {
				t.Fatal("previously accepted null argument value no longer captures")
			}
			beforeQueue, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil {
				t.Fatal(err)
			}
			before = len(f.messages(t))
			scheduled := strings.Replace(base, `"subject":`, fmt.Sprintf(`"send_at":%d,"subject":`, due), 1)
			if w := f.request(scheduled); w.Code != http.StatusAccepted || len(f.messages(t)) != before {
				t.Fatal("valid scheduled request did not queue cleanly")
			}
			afterQueue, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(afterQueue) != len(beforeQueue)+1 {
				t.Fatal("valid scheduled request was not queued")
			}
			if f.other != "" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("captures crossed environments")
				}
			}
		})
	}
}
