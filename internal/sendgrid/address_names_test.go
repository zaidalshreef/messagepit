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

func TestEmailAddressDisplayNamesAreValidatedBeforeCapture(t *testing.T) {
	const sender = `"from":{"email":"sender@example.test","name":"Sender, Test"}`
	const second = `{"to":[{"email":"second@example.test","name":"فريق الاختبار"}]}`
	const base = `{` + sender + `,"subject":"Synthetic","personalizations":[{"to":[{"email":"first@example.test","name":"First, User"}],"cc":[{"email":"copy@example.test","name":"Copy User"}]},` + second + `],"content":[{"type":"text/plain","value":"Synthetic"}]}`
	mutate := func(old, replacement string) string { return strings.Replace(base, old, replacement, 1) }
	cases := []struct{ name, payload string }{
		{"global sender", mutate(sender, `"from":{"email":"sender@example.test","name":"Bad\u0000name"}`)},
		{"encoded global sender", mutate(sender, `"from":{"email":"=?UTF-8?Q?Bad=00name?= <sender@example.test>"}`)},
		{"to recipient", mutate(second, `{"to":[{"email":"second@example.test","name":"Bad\u0000name"}]}`)},
		{"encoded to recipient", mutate(second, `{"to":[{"email":"=?UTF-8?Q?Bad=00name?= <second@example.test>"}]}`)},
		{"cc recipient", mutate(second, `{"to":[{"email":"second@example.test"}],"cc":[{"email":"copy@example.test","name":"Bad\u007fname"}]}`)},
		{"bcc recipient", mutate(second, `{"to":[{"email":"second@example.test"}],"bcc":[{"email":"blind@example.test","name":"Bad\u0000name"}]}`)},
		{"personalized sender", mutate(second, `{"to":[{"email":"second@example.test"}],"from":{"email":"sender@example.test","name":"Bad\u0000name"}}`)},
		{"encoded reply", strings.Replace(base, `"subject":`, `"reply_to":{"email":"=?UTF-8?Q?Bad=00name?= <reply@example.test>"},"subject":`, 1)},
		{"mixed scheduled recipient", mutate(second, fmt.Sprintf(`{"to":[{"email":"second@example.test","name":"Bad\r\nname"}],"send_at":%d}`, time.Now().Add(time.Hour).Unix()))},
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
					if w.Code != http.StatusBadRequest {
						t.Errorf("invalid display name returned %d", w.Code)
					}
					if len(f.messages(t)) != before {
						t.Error("invalid display name created a capture")
					}
					after, err := storage.ListScheduledEmails(context.Background(), f.environment)
					if err != nil || len(after) != len(queued) {
						t.Errorf("invalid display name changed the queue: %v", err)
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
			for _, item := range messages {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || message.From == nil || message.From.Name != "Sender, Test" || len(message.To) != 1 {
					t.Fatal("valid sender or recipient did not survive capture")
				}
				switch message.To[0].Address {
				case "first@example.test":
					seen["first"] = message.To[0].Name == "First, User" && len(message.Cc) == 1 && message.Cc[0].Name == "Copy User"
				case "second@example.test":
					seen["second"] = message.To[0].Name == "فريق الاختبار"
				}
			}
			if !seen["first"] || !seen["second"] {
				t.Fatal("valid punctuation or Unicode display names changed")
			}
			encodedName := mutate(sender, `"from":{"email":"=?UTF-8?Q?Sender=2C_Test?= <sender@example.test>"}`)
			if w := f.request(encodedName); w.Code != http.StatusAccepted {
				t.Fatal("valid encoded display name was rejected")
			}
			beforeQueue, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil {
				t.Fatal(err)
			}
			before = len(f.messages(t))
			scheduled := strings.Replace(base, `"subject":`, fmt.Sprintf(`"send_at":%d,"subject":`, time.Now().Add(time.Hour).Unix()), 1)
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
