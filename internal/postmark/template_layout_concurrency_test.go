package postmark

import (
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"modernc.org/sqlite"
)

var layoutReadGateNumber atomic.Uint64

func TestLayoutResolutionConcurrentChanges(t *testing.T) {
	for _, change := range []string{"layout-edit", "detach-and-delete"} {
		t.Run(change, func(t *testing.T) {
			entered, release := make(chan struct{}, 1), make(chan struct{})
			var armed atomic.Bool
			function := fmt.Sprintf("layout_read_gate_%d", layoutReadGateNumber.Add(1))
			if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
				if armed.CompareAndSwap(true, false) {
					entered <- struct{}{}
					select {
					case <-release:
					case <-time.After(8 * time.Second):
						return nil, fmt.Errorf("synthetic read timed out")
					}
				}
				return args[0], nil
			}); err != nil {
				t.Fatal(err)
			}
			f := newValidationFixture(t, "local")
			actor := websession.WithServicePrincipal(t.Context(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
			layout, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Old {{{ @content }}}", HTML: "<old>{{{ @content }}}</old>"})
			if err != nil {
				t.Fatal(err)
			}
			item, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "Body", HTML: "<b>Body</b>", LayoutID: layout.ID})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Exec(`ALTER TABLE email_templates RENAME TO email_templates_backing`); err != nil {
				t.Fatal(err)
			}
			subject := "Subject"
			text := "TextBody"
			if change == "layout-edit" {
				text = `CASE WHEN Kind = 'Layout' THEN ` + function + `(TextBody) ELSE TextBody END`
			} else {
				subject = `CASE WHEN Kind = 'Standard' THEN ` + function + `(Subject) ELSE Subject END`
			}
			view := `CREATE VIEW email_templates AS SELECT ID, EnvironmentID, Name, Reference, ` + subject + ` AS Subject, ` + text + ` AS TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID FROM email_templates_backing`
			if _, err := f.db.Exec(view); err != nil {
				t.Fatal(err)
			}
			armed.Store(true)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				result <- f.request("/email/withTemplate", `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateModel":{}}`, f.writer)
			}()
			select {
			case <-entered:
			case <-time.After(8 * time.Second):
				close(release)
				t.Fatal("template read did not reach gate")
			}
			if change == "layout-edit" {
				if _, err := f.db.Exec(`UPDATE email_templates_backing SET TextBody='New {{{ @content }}}', HTMLBody='<new>{{{ @content }}}</new>', Revision=Revision+1 WHERE ID=?`, layout.ID); err != nil {
					close(release)
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`DELETE FROM email_templates_backing WHERE ID=?`, layout.ID); err == nil {
					close(release)
					t.Fatal("concurrent delete orphaned a referenced layout")
				}
			} else {
				if _, err := f.db.Exec(`UPDATE email_templates_backing SET LayoutID='', Revision=Revision+1 WHERE ID=?`, item.ID); err != nil {
					close(release)
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`DELETE FROM email_templates_backing WHERE ID=?`, layout.ID); err != nil {
					close(release)
					t.Fatal(err)
				}
			}
			close(release)
			var w *httptest.ResponseRecorder
			select {
			case w = <-result:
			case <-time.After(8 * time.Second):
				t.Fatal("capture did not recover")
			}
			messages, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			if change == "layout-edit" {
				if w.Code != http.StatusOK || len(messages) != 1 {
					t.Fatalf("layout edit returned %d or lost capture", w.Code)
				}
				message, err := storage.ReadMessage(messages[0].ID)
				if err != nil || !strings.Contains(message.Text, "Old Body") || !strings.Contains(message.HTML, "<old><b>Body</b></old>") || strings.Contains(message.Text+message.HTML, "New") {
					t.Fatal("concurrent layout edit produced a mixed snapshot")
				}
			} else {
				if w.Code != http.StatusUnprocessableEntity || len(messages) != 0 {
					t.Fatalf("stale link returned %d or captured mail", w.Code)
				}
				if w := f.request("/email/withTemplate", `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateModel":{}}`, f.writer); w.Code != http.StatusOK {
					t.Fatalf("retry after detach returned %d", w.Code)
				}
			}
		})
	}
}
