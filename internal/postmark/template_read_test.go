package postmark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

type clientTemplateResult struct {
	TemplateID         int64 `json:"TemplateId"`
	AssociatedServerID int64 `json:"AssociatedServerId"`
	Name, Subject      string
	HtmlBody, TextBody string
	Alias              *string
	Active             bool
	TemplateType       string
	LayoutTemplate     *string
}

type clientTemplatePage struct {
	TotalCount int
	Templates  []clientTemplateResult
}

func templateReadRequest(f validationFixture, path, identifier, environment, secret string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	w := httptest.NewRecorder()
	if identifier == "" {
		ListClientTemplates(w, r)
	} else {
		r = mux.SetURLVars(r, map[string]string{"template": identifier})
		GetClientTemplate(w, r)
	}
	return w
}

func TestScopedClientTemplateListAndDetail(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			ctx := context.Background()
			actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			var otherSecret string
			if mode == "local" {
				actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
				_, otherSecret, _ = storage.IssueServiceToken(ctx, f.other, "other viewer", access.Viewer, time.Hour)
			}
			for _, item := range []storage.EmailTemplate{
				{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Private template body"},
				{Name: "No alias", Subject: "Unreferenced", Text: "Synthetic"},
				{Name: "Numeric", Reference: "33", Subject: "Legacy numeric", Text: "Synthetic"},
			} {
				if _, err := storage.CreateEmailTemplate(actor, f.env, item); err != nil {
					t.Fatal(err)
				}
			}
			read := func(query, id, environment, secret string) *httptest.ResponseRecorder {
				return templateReadRequest(f, "/templates"+query, id, environment, secret)
			}
			var all clientTemplatePage
			w := read("?count=100&offset=0", "", f.env, f.viewer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &all) != nil || all.TotalCount != 3 || len(all.Templates) != 3 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("list returned %d with unexpected page", w.Code)
			}
			var welcome int64
			for _, item := range all.Templates {
				if item.TemplateID <= 0 || item.TemplateID > 9007199254740991 || !item.Active || item.TemplateType != "Standard" || item.LayoutTemplate != nil {
					t.Fatal("invalid local template list item")
				}
				if item.Alias != nil && *item.Alias == "welcome" {
					welcome = item.TemplateID
				}
			}
			if welcome == 0 {
				t.Fatal("symbolic alias missing from list")
			}
			var detail clientTemplateResult
			w = read("", "welcome", f.env, f.viewer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.TemplateID != welcome || detail.AssociatedServerID <= 0 || detail.AssociatedServerID > 9007199254740991 || detail.TextBody != "Private template body" {
				t.Fatalf("alias detail returned %d or wrong template", w.Code)
			}
			var byID clientTemplateResult
			id := fmt.Sprint(welcome)
			w = read("", id, f.env, f.viewer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &byID) != nil || byID.TemplateID != detail.TemplateID || byID.AssociatedServerID != detail.AssociatedServerID {
				t.Fatalf("numeric detail returned %d or wrong identity", w.Code)
			}
			var legacy clientTemplateResult
			w = read("", "33", f.env, f.viewer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &legacy) != nil || legacy.Subject != "Legacy numeric" || legacy.TemplateID == 33 || legacy.Alias != nil {
				t.Fatalf("legacy numeric reference returned %d or wrong identity", w.Code)
			}
			for index, expected := range all.Templates {
				var page clientTemplatePage
				w = read(fmt.Sprintf("?count=1&offset=%d", index), "", f.env, f.viewer)
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Templates) != 1 || page.Templates[0].TemplateID != expected.TemplateID || page.TotalCount != 3 {
					t.Fatalf("page %d was inconsistent", index)
				}
			}
			for _, tc := range []struct {
				query  string
				total  int
				length int
			}{
				{"?count=1&offset=1", 3, 1}, {"?count=1&offset=3", 3, 0}, {"?count=500", 3, 3},
				{"?templateType=Standard", 3, 3}, {"?templateType=Layout", 0, 0},
				{"?layoutTemplate=not-used", 0, 0},
			} {
				var page clientTemplatePage
				w = read(tc.query, "", f.env, f.viewer)
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.TotalCount != tc.total || len(page.Templates) != tc.length {
					t.Fatalf("query %q returned %d or wrong page", tc.query, w.Code)
				}
			}
			for _, query := range []string{"?count=0", "?count=501", "?offset=-1", "?offset=10001", "?offset=9999999999999999999999", "?count=1&COUNT=1", "?templateType=unknown", "?unknown=x"} {
				if w := read(query, "", f.env, f.viewer); w.Code != http.StatusBadRequest {
					t.Fatalf("invalid query %q returned %d", query, w.Code)
				}
			}
			if w := read("", "welcome", f.other, otherSecret); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Private") {
				t.Fatalf("other environment read returned %d", w.Code)
			}
			if mode == "local" {
				if w := read("", "welcome", f.env, "wrong"); w.Code != http.StatusUnauthorized {
					t.Fatalf("invalid credential returned %d", w.Code)
				}
				reader, secret, err := storage.IssueServiceToken(ctx, f.env, "revoked reader", access.Viewer, time.Hour)
				if err != nil || storage.RevokeServiceToken(ctx, f.env, reader.ID) != nil {
					t.Fatal("reader revocation setup failed")
				}
				if w := read("", "welcome", f.env, secret); w.Code != http.StatusUnauthorized {
					t.Fatalf("revoked reader returned %d", w.Code)
				}
			}
		})
	}
}

func TestClientTemplateReadUnavailableInStandalone(t *testing.T) {
	f := newValidationFixture(t, "standalone")
	for _, id := range []string{"", "welcome"} {
		if w := templateReadRequest(f, "/templates", id, "", ""); w.Code != http.StatusNotFound {
			t.Fatalf("standalone template read returned %d", w.Code)
		}
	}
}
