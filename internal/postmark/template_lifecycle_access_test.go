package postmark

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
	"modernc.org/sqlite"
)

var templateWriteGateNumber atomic.Uint64

func TestClientTemplateWriteRechecksInFlightAccess(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("template_write_gate_%d", templateWriteGateNumber.Add(1))
	if err := sqlite.RegisterScalarFunction(function, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if armed.CompareAndSwap(true, false) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				return nil, fmt.Errorf("synthetic lookup timed out")
			}
		}
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	f := newValidationFixture(t, "local")
	if w := f.createTemplate(strings.NewReader(validClientTemplate), f.writer, f.env); w.Code != http.StatusOK {
		t.Fatal("synthetic template setup failed")
	}
	if _, err := f.db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`ALTER TABLE email_templates RENAME TO email_templates_backing`); err != nil {
		t.Fatal(err)
	}
	// A synthetic view pauses the lookup even for a missing alias. This changes
	// only the test fixture, not production schema or authorization.
	if _, err := f.db.Exec(`CREATE VIEW email_templates AS SELECT ID, EnvironmentID, Name, ` + function + `(Reference) AS Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID FROM email_templates_backing`); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		for _, lookup := range []string{"found", "missing", "corrupt"} {
			for _, change := range []string{"revoked", "downgraded"} {
				t.Run(method+"/"+lookup+"/"+change, func(t *testing.T) {
					if _, err := f.db.Exec(`UPDATE service_tokens SET Revoked=0, Role='developer' WHERE ID=?`, f.tokenID); err != nil {
						t.Fatal(err)
					}
					subject, identifier := "Hello {{name}}", "welcome"
					if lookup == "corrupt" {
						subject = ""
					} else if lookup == "missing" {
						identifier = "missing"
					}
					if _, err := f.db.Exec(`UPDATE email_templates_backing SET Subject=? WHERE Reference='welcome'`, subject); err != nil {
						t.Fatal(err)
					}
					_, _, lookupErr := storage.GetEmailClientTemplate(context.Background(), f.env, identifier)
					if lookup == "found" && lookupErr != nil || lookup == "missing" && !errors.Is(lookupErr, storage.ErrEmailTemplateNotFound) || lookup == "corrupt" && !errors.Is(lookupErr, storage.ErrUnreadableEmailTemplate) {
						t.Fatalf("unexpected initial lookup result: %v", lookupErr)
					}
					armed.Store(true)
					responses := make(chan *httptest.ResponseRecorder, 1)
					go func() {
						responses <- f.mutateClientTemplate(method, identifier, strings.NewReader(`{"Name":"Changed"}`), f.writer, f.env)
					}()
					select {
					case <-entered:
					case <-time.After(5 * time.Second):
						t.Fatal("lookup did not pause")
					}
					var err error
					if change == "revoked" {
						_, err = f.db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, f.tokenID)
					} else {
						_, err = f.db.Exec(`UPDATE service_tokens SET Role='viewer' WHERE ID=?`, f.tokenID)
					}
					release <- struct{}{}
					if err != nil {
						t.Fatal(err)
					}
					select {
					case w := <-responses:
						requireTemplateError(t, w, http.StatusUnauthorized, 10)
						if strings.Contains(w.Body.String(), "Template not found") || strings.Contains(w.Body.String(), "Unable to") {
							t.Fatal("revoked writer learned template state")
						}
					case <-time.After(5 * time.Second):
						t.Fatal("lookup did not finish")
					}
				})
			}
		}
	}
	var name string
	var revision int
	if err := f.db.QueryRow(`SELECT Name, Revision FROM email_templates_backing WHERE Reference='welcome'`).Scan(&name, &revision); err != nil || name != "Welcome" || revision != 1 {
		t.Fatal("unauthorized write changed the template")
	}
	if _, err := f.db.Exec(`DROP VIEW email_templates`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`ALTER TABLE email_templates_backing RENAME TO email_templates`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE email_templates SET Subject='Hello {{name}}' WHERE Reference='welcome'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE service_tokens SET Revoked=0, Role='developer' WHERE ID=?`, f.tokenID); err != nil {
		t.Fatal(err)
	}
	if w := f.mutateClientTemplate(http.MethodPut, "welcome", strings.NewReader(`{"Name":"Recovered"}`), f.writer, f.env); w.Code != http.StatusOK {
		t.Fatalf("authorized retry returned %d: %s", w.Code, w.Body.String())
	}
}
