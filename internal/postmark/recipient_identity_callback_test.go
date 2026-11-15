package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

// The local mailbox identity rule keeps distinct local parts separate, even
// when Unicode case folding would otherwise equate them.
func TestCaseDistinctRecipientCallbacks(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			body := `{"From":"sender@example.test","To":"UserΣ@example.test","Bcc":"userσ@example.test","Subject":"Synthetic","TextBody":"Body"}`
			if w := f.request("/email", body, f.writer); w.Code != http.StatusOK {
				t.Fatalf("capture status=%d", w.Code)
			}
			items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
			if err != nil || len(items) != 1 {
				t.Fatalf("captures=%d err=%v", len(items), err)
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message == nil || len(message.To) != 1 || len(message.Bcc) != 1 || message.To[0].Address != "UserΣ@example.test" || message.Bcc[0].Address != "userσ@example.test" {
				t.Fatalf("capture did not retain both recipients: %v", err)
			}
			rows, err := f.db.QueryContext(context.Background(), `SELECT Recipient, Events FROM email_callback_jobs WHERE EnvironmentID = ? AND RecordID = ?`, f.env, items[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			want := map[string]bool{"UserΣ@example.test": true, "userσ@example.test": true}
			for rows.Next() {
				var recipient, encoded string
				if err := rows.Scan(&recipient, &encoded); err != nil {
					t.Fatal(err)
				}
				if !want[recipient] {
					t.Fatalf("unexpected or repeated callback recipient %q", recipient)
				}
				delete(want, recipient)
				var events []struct {
					Body json.RawMessage `json:"body"`
				}
				if err := json.Unmarshal([]byte(encoded), &events); err != nil || len(events) == 0 {
					t.Fatalf("missing callback events for %q: %v", recipient, err)
				}
				for _, event := range events {
					var data []map[string]any
					if json.Unmarshal(event.Body, &data) != nil || len(data) != 1 || data[0]["email"] != recipient {
						t.Fatalf("callback event did not preserve recipient %q", recipient)
					}
				}
			}
			if err := rows.Err(); err != nil || len(want) != 0 {
				t.Fatalf("missing callback recipients %v: %v", want, err)
			}
		})
	}
}
