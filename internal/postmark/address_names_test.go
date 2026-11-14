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

func TestDecodedAddressNamesAreValidatedBeforeCapture(t *testing.T) {
	const bad = `=?UTF-8?Q?Bad=00name?= <bad@example.test>`
	makeMessage := func(field, value string) string {
		fields := map[string]string{
			"From": "sender@example.test", "To": "one@example.test",
			"Subject": "Synthetic", "TextBody": "Synthetic",
		}
		fields[field] = value
		encoded, _ := json.Marshal(fields)
		return string(encoded)
	}
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			for _, tc := range []struct{ field, value string }{
				{"From", bad},
				{"To", `one@example.test, ` + bad},
				{"Cc", bad},
				{"Bcc", bad},
				{"ReplyTo", `reply@example.test, ` + bad},
				{"From", `=?UTF-8?Q?Bad=C2=85name?= <bad@example.test>`},
				{"To", `=?UTF-8?Q?Bad=09name?= <bad@example.test>`},
			} {
				t.Run(tc.field+"/"+tc.value, func(t *testing.T) {
					w := f.request("/email", makeMessage(tc.field, tc.value), f.writer)
					var response result
					if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != 300 {
						t.Errorf("decoded control in %s returned %d", tc.field, w.Code)
					}
					if count := storage.CountTotal(); count != 0 {
						t.Errorf("decoded control in %s created a capture", tc.field)
					}
				})
			}
			invalid := makeMessage("To", bad)
			if w := f.request("/email", invalid, f.writer, "true"); w.Code != http.StatusUnprocessableEntity {
				t.Errorf("validation-only request accepted a decoded control: %d", w.Code)
			}
			if mode == "local" {
				if w := f.request("/email", invalid, f.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer bypassed send authorization: %d", w.Code)
				}
			}
			f.assertEmpty(t)

			valid := `{"From":"\"Sender, QA\" <sender@example.test>","To":"\"One, QA\" <one@example.test>, =?UTF-8?Q?Two=2C_QA?= <two@example.test>","Cc":"فريق الاختبار <copy@example.test>","Bcc":"blind@example.test","ReplyTo":"first@example.test, second@example.test","Subject":"Named recovery","TextBody":"Synthetic"}`
			if w := f.request("/email", valid, f.writer); w.Code != http.StatusOK {
				t.Fatalf("valid named-address retry returned %d", w.Code)
			}
			var items []storage.MessageSummary
			var err error
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(f.env, 0, 0, 10)
			}
			if err != nil || len(items) != 1 {
				t.Fatalf("valid retry produced %d captures: %v", len(items), err)
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.From == nil || message.From.Name != "Sender, QA" || len(message.To) != 2 || message.To[0].Name != "One, QA" || message.To[1].Name != "Two, QA" || len(message.Cc) != 1 || message.Cc[0].Name != "فريق الاختبار" || len(message.Bcc) != 1 || len(message.ReplyTo) != 2 {
				t.Fatal("valid display names or reply addresses changed")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("capture crossed environments")
				}
			}
		})
	}
}

func TestDecodedAddressNamesKeepBatchAndTemplateIsolation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			invalid := strings.Replace(validValidationMessage, `"To":"recipient@example.test"`, `"To":"=?UTF-8?Q?Bad=00name?= <bad@example.test>"`, 1)
			batch := `[` + validValidationMessage + `,` + invalid + `,` + validValidationMessage + `]`
			w := f.request("/email/batch", batch, f.writer)
			var results []result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode != 300 || results[2].ErrorCode != 0 || storage.CountTotal() != 2 {
				t.Errorf("mixed batch returned %d or wrong ordered outcomes", w.Code)
			}
			if mode == "standalone" {
				return
			}
			ctx := context.Background()
			actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			if mode == "local" {
				actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
			}
			if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "Synthetic"}); err != nil {
				t.Fatal(err)
			}
			before := storage.CountTotal()
			badTemplate := `{"From":"sender@example.test","To":"=?UTF-8?Q?Bad=00name?= <bad@example.test>","TemplateAlias":"welcome","TemplateModel":{}}`
			if w := f.request("/email/withTemplate", badTemplate, f.writer); w.Code != http.StatusUnprocessableEntity || storage.CountTotal() != before {
				t.Errorf("template request accepted a decoded control: %d", w.Code)
			}
			validTemplate := `{"From":"sender@example.test","To":"\"User, QA\" <one@example.test>","TemplateAlias":"welcome","TemplateModel":{}}`
			if w := f.request("/email/withTemplate", validTemplate, f.writer); w.Code != http.StatusOK || storage.CountTotal() != before+1 {
				t.Errorf("valid template retry returned %d", w.Code)
			}
		})
	}
}
