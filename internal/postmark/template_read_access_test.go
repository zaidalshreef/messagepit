package postmark

import (
	"context"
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
	"github.com/gorilla/mux"
	"modernc.org/sqlite"
)

var templateReadGateNumber atomic.Uint64

func TestClientTemplateReadsRecheckAccessAndOwnership(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var armed atomic.Bool
	function := fmt.Sprintf("template_read_gate_%d", templateReadGateNumber.Add(1))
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
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	template, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Private template", Reference: "welcome", Subject: "Private subject", Text: "Private template body"})
	if err != nil {
		t.Fatal(err)
	}
	var clientID, serverID int64
	if err := f.db.QueryRow(`SELECT i.ClientID, e.ServerID FROM template_client_identities i JOIN template_client_environments e ON e.EnvironmentID=i.EnvironmentID WHERE i.TemplateID=?`, template.ID).Scan(&clientID, &serverID); err != nil {
		t.Fatal(err)
	}
	reader, secret, err := storage.IssueServiceToken(ctx, f.env, "reader", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`ALTER TABLE email_templates RENAME TO email_templates_backing`); err != nil {
		t.Fatal(err)
	}
	// Deliberately permit a synthetic out-of-band move so the response recheck
	// is still exercised even though normal writes now enforce environment ownership.
	if _, err := f.db.Exec(`DROP TRIGGER validate_email_layout_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE VIEW email_templates AS SELECT ID, EnvironmentID, ` + function + `(Name) AS Name, Reference, ` + function + `(Subject) AS Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID FROM email_templates_backing`); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"list", "detail"} {
		for _, change := range []string{"revoked", "expired", "token-moved", "moved", "changed", "body", "identity", "server", "canceled"} {
			if endpoint == "list" && change == "body" {
				continue
			}
			t.Run(endpoint+"/"+change, func(t *testing.T) {
				if _, err := f.db.Exec(`UPDATE service_tokens SET Revoked=0, EnvironmentID=?, Expires=? WHERE ID=?`, f.env, time.Now().Add(time.Hour).UnixMilli(), reader.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`UPDATE email_templates_backing SET EnvironmentID=?, Name='Private template', TextBody='Private template body', Revision=1 WHERE ID=?`, f.env, template.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`UPDATE template_client_identities SET ClientID=? WHERE TemplateID=?`, clientID, template.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`UPDATE template_client_environments SET ServerID=? WHERE EnvironmentID=?`, serverID, f.env); err != nil {
					t.Fatal(err)
				}
				armed.Store(true)
				requestContext, cancel := context.WithCancel(ctx)
				defer cancel()
				responses := make(chan *httptest.ResponseRecorder, 1)
				go func() {
					r := httptest.NewRequest(http.MethodGet, "/templates", nil).WithContext(requestContext)
					r.RemoteAddr = "127.0.0.1:1234"
					r.Header.Set(tokenHeader, secret)
					w := httptest.NewRecorder()
					if endpoint == "list" {
						ListClientTemplates(w, r)
					} else {
						r = mux.SetURLVars(r, map[string]string{"template": "welcome"})
						GetClientTemplate(w, r)
					}
					responses <- w
				}()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("read did not pause")
				}
				var resultErr error
				switch change {
				case "revoked":
					_, resultErr = f.db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, reader.ID)
				case "expired":
					_, resultErr = f.db.Exec(`UPDATE service_tokens SET Expires=0 WHERE ID=?`, reader.ID)
				case "token-moved":
					_, resultErr = f.db.Exec(`UPDATE service_tokens SET EnvironmentID=? WHERE ID=?`, f.other, reader.ID)
				case "moved":
					_, resultErr = f.db.Exec(`UPDATE email_templates_backing SET EnvironmentID=? WHERE ID=?`, f.other, template.ID)
				case "changed":
					_, resultErr = f.db.Exec(`UPDATE email_templates_backing SET Name='Changed', Revision=Revision+1 WHERE ID=?`, template.ID)
				case "body":
					_, resultErr = f.db.Exec(`UPDATE email_templates_backing SET TextBody='Changed' WHERE ID=?`, template.ID)
				case "identity":
					_, resultErr = f.db.Exec(`UPDATE template_client_identities SET ClientID=? WHERE TemplateID=?`, clientID+1000, template.ID)
				case "server":
					_, resultErr = f.db.Exec(`UPDATE template_client_environments SET ServerID=? WHERE EnvironmentID=?`, serverID+1000, f.env)
				case "canceled":
					cancel()
				}
				release <- struct{}{}
				if resultErr != nil {
					t.Fatal(resultErr)
				}
				select {
				case w := <-responses:
					if change == "canceled" {
						if w.Body.Len() != 0 {
							t.Fatal("canceled read exposed a response body")
						}
						return
					}
					if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Private") {
						t.Fatalf("%s returned %d or exposed data", change, w.Code)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("read did not finish")
				}
			})
		}
	}
}

func TestClientTemplateReadFailureAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	template, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Private", Reference: "welcome", Subject: "Private subject", Text: "Private body"})
	if err != nil {
		t.Fatal(err)
	}
	var clientID int64
	if err := f.db.QueryRow(`SELECT ClientID FROM template_client_identities WHERE TemplateID=?`, template.ID).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	request := func(id string) *httptest.ResponseRecorder {
		return templateReadRequest(f, "/templates", id, f.env, f.viewer)
	}
	if _, err := f.db.Exec(`DELETE FROM template_client_identities WHERE TemplateID=?`, template.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "welcome"} {
		if w := request(id); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "Private") {
			t.Fatalf("missing identity returned %d or exposed data", w.Code)
		}
	}
	if _, err := f.db.Exec(`INSERT INTO template_client_identities (TemplateID, EnvironmentID, ClientID) VALUES (?,?,?)`, template.ID, f.env, clientID); err != nil {
		t.Fatal(err)
	}
	if w := request("welcome"); w.Code != http.StatusOK {
		t.Fatalf("identity repair did not recover: %d", w.Code)
	}
	defer func() {
		for len(outboundReadSlots) > 0 {
			<-outboundReadSlots
		}
	}()
	for range cap(outboundReadSlots) {
		outboundReadSlots <- struct{}{}
	}
	if w := request("welcome"); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "1" {
		t.Fatal("template read capacity was not bounded")
	}
	for range cap(outboundReadSlots) {
		<-outboundReadSlots
	}
	if w := request("welcome"); w.Code != http.StatusOK {
		t.Fatal("template read did not recover after capacity was released")
	}
}
