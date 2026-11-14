package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestEmailUnicodeLengthLimits(t *testing.T) {
	const suffix = " <sender@example.test>"
	validFrom := strings.Repeat("ع", 255-len(suffix)) + suffix
	validSubject := strings.Repeat("😀", 1000)
	cases := []struct {
		name, from, subject string
		status              int
	}{
		{"Arabic sender at limit", validFrom, "Test", http.StatusOK},
		{"Arabic sender over limit", "ع" + validFrom, "Test", http.StatusUnprocessableEntity},
		{"emoji subject at limit", "sender@example.test", validSubject, http.StatusOK},
		{"emoji subject over limit", "sender@example.test", validSubject + "a", http.StatusUnprocessableEntity},
		{"ASCII subject at limit", "sender@example.test", strings.Repeat("a", 2000), http.StatusOK},
		{"ASCII subject over limit", "sender@example.test", strings.Repeat("a", 2001), http.StatusUnprocessableEntity},
	}
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					data, err := json.Marshal(map[string]string{"From": tc.from, "To": "recipient@example.test", "Subject": tc.subject, "TextBody": "Synthetic"})
					if err != nil {
						t.Fatal(err)
					}
					w := f.request("/email", string(data), f.writer, "true")
					if w.Code != tc.status {
						t.Fatalf("got HTTP %d, want %d", w.Code, tc.status)
					}
				})
			}
			f.assertEmpty(t)
		})
	}
}

func TestTemplateRenderedUnicodeSubjectLimit(t *testing.T) {
	f := newValidationFixture(t, "local")
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	_, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Unicode", Reference: "unicode", Subject: "Hello {{name}}", Text: "Synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		count  int
		status int
	}{{"at limit", 997, http.StatusOK}, {"over limit", 998, http.StatusUnprocessableEntity}} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"From": "sender@example.test", "To": "recipient@example.test", "TemplateAlias": "unicode", "TemplateModel": map[string]string{"name": strings.Repeat("😀", tc.count)}})
			if err != nil {
				t.Fatal(err)
			}
			w := f.request("/email/withTemplate", string(data), f.writer, "true")
			if w.Code != tc.status {
				t.Fatalf("got HTTP %d, want %d", w.Code, tc.status)
			}
		})
	}
	f.assertEmpty(t)
}

func TestEmailUnicodeLimitsInBatchCapture(t *testing.T) {
	f := newValidationFixture(t, "local")
	name := strings.Repeat("ع", 125)
	subject := strings.Repeat("😀", 1000)
	message := func(subject string) map[string]string {
		return map[string]string{"From": name + " <sender@example.test>", "To": "recipient@example.test", "Subject": subject, "TextBody": "Synthetic"}
	}
	data, err := json.Marshal([]map[string]string{message(subject), message(subject + "a")})
	if err != nil {
		t.Fatal(err)
	}
	w := f.request("/email/batch", string(data), f.writer)
	var results []result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 2 || results[0].ErrorCode != 0 || results[1].ErrorCode == 0 {
		t.Fatalf("batch did not accept only the valid message: HTTP %d", w.Code)
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected one capture, got %d: %v", len(items), err)
	}
	messageRead, err := storage.ReadMessage(items[0].ID)
	if err != nil || messageRead.From == nil || messageRead.From.Name != name || messageRead.Subject != subject {
		t.Fatal("captured sender or subject changed")
	}
	other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
	if err != nil || len(other) != 0 {
		t.Fatal("capture reached a different environment")
	}
}
