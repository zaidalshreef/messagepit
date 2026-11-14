package postmark

import (
	"net/http"
	"testing"
)

func TestQuotedCallbackRecipients(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			body := `{"From":"sender@example.test","To":"\"User@tag\"@example.test","Bcc":"\"Blind Name\"@example.test","Subject":"Synthetic","TextBody":"Body"}`
			if mode == "local" {
				if w := f.request("/email", body, f.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer status=%d", w.Code)
				}
				f.assertEmpty(t)
			}
			if w := f.request("/email", body, f.writer); w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			var count int
			if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs WHERE Recipient IN (?, ?)`, `"User@tag"@example.test`, `"Blind Name"@example.test`).Scan(&count); err != nil || count != 2 {
				t.Fatalf("callback jobs=%d err=%v", count, err)
			}
		})
	}
}
