package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestDynamicTemplateLayoutAndScheduledSnapshot(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			if mode == "local" {
				actor = websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer})
			}
			layoutInput := storage.EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Old {{company}} {{{ @content }}}"}
			layout, err := storage.CreateEmailTemplate(actor, f.environment, layoutInput)
			if err != nil {
				t.Fatal(err)
			}
			item, err := storage.CreateEmailTemplate(actor, f.environment, storage.EmailTemplate{Name: "Welcome", Subject: "Hello {{name}}", Text: "Dear {{name}}", LayoutID: layout.ID})
			if err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(`{"from":{"email":"sender@example.test"},"template_id":%q,"send_at":%d,"personalizations":[{"to":[{"email":"recipient@example.test"}],"dynamic_template_data":{"name":"Ali","company":"MIM"}}]}`, item.ID, time.Now().Add(time.Hour).Unix())
			if w := f.request(body); w.Code != http.StatusAccepted {
				t.Fatalf("scheduled send returned %d: %s", w.Code, w.Body.String())
			}
			layoutInput.Text = "New {{company}} {{{ @content }}}"
			if _, err := storage.UpdateEmailTemplate(actor, f.environment, layout.ID, layout.Revision, layoutInput); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var payload string
			if err := db.QueryRow(`SELECT Payload FROM scheduled_emails WHERE EnvironmentID = ?`, f.environment).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			var queued struct{ Captures []struct{ Body []byte } }
			if json.Unmarshal([]byte(payload), &queued) != nil || len(queued.Captures) != 1 || !strings.Contains(string(queued.Captures[0].Body), "Old MIM Dear Ali") || strings.Contains(string(queued.Captures[0].Body), "New MIM") {
				t.Fatal("queued MIME did not retain the layout at submission")
			}
			body = fmt.Sprintf(`{"from":{"email":"sender@example.test"},"template_id":%q,"personalizations":[{"to":[{"email":"recipient@example.test"}],"dynamic_template_data":{"name":"Ali","company":"MIM"}}]}`, item.ID)
			if w := f.request(body); w.Code != http.StatusAccepted {
				t.Fatalf("current send returned %d: %s", w.Code, w.Body.String())
			}
			messages := f.messages(t)
			if len(messages) != 1 {
				t.Fatal("current send missing")
			}
			message, err := storage.ReadMessage(messages[0].ID)
			if err != nil || !strings.Contains(message.Text, "New MIM Dear Ali") {
				t.Fatal("current send did not use the updated layout")
			}
			direct := fmt.Sprintf(`{"from":{"email":"sender@example.test"},"template_id":%q,"personalizations":[{"to":[{"email":"recipient@example.test"}],"dynamic_template_data":{}}]}`, layout.ID)
			if w := f.request(direct); w.Code != http.StatusBadRequest {
				t.Fatalf("direct layout send returned %d", w.Code)
			}
		})
	}
}
