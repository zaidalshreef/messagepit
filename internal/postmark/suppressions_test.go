package postmark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func suppressionRequest(f validationFixture, method, stream, query, body, secret, environment string) *httptest.ResponseRecorder {
	path := "/message-streams/" + stream + "/suppressions"
	if method == http.MethodGet {
		path += "/dump"
	} else if method == http.MethodDelete {
		path += "/delete"
		method = http.MethodPost
	}
	if query != "" {
		path += "?" + query
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	if f.mode == "open" {
		if environment == "" {
			environment = f.env
		}
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"stream": stream})
	w := httptest.NewRecorder()
	switch {
	case method == http.MethodGet:
		ListSuppressions(w, r)
	case strings.Contains(path, "/delete"):
		DeleteSuppressions(w, r)
	default:
		CreateSuppressions(w, r)
	}
	return w
}

func TestSuppressionsAdapterLifecycle(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			create := `{"Suppressions":[{"EmailAddress":"User@EXAMPLE.test"},{"EmailAddress":"invalid"},{"EmailAddress":"other@example.test"}]}`
			w := suppressionRequest(f, http.MethodPost, "outbound", "", create, f.writer, "")
			var changed struct{ Suppressions []suppressionStatus }
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &changed) != nil || len(changed.Suppressions) != 3 || changed.Suppressions[0].Status != "Suppressed" || changed.Suppressions[0].Message != nil || changed.Suppressions[1].Status != "Failed" || changed.Suppressions[1].Message == nil || changed.Suppressions[2].Status != "Suppressed" {
				t.Fatalf("create returned %d: %s", w.Code, w.Body.String())
			}
			secret := f.writer
			if mode == "local" {
				secret = f.viewer
			}
			query := url.Values{"emailAddress": {"User@example.test"}, "origin": {"Customer"}, "suppressionReason": {"ManualSuppression"}, "count": {"100"}, "offset": {"0"}, "fromDate": {time.Now().UTC().Format("2006-01-02")}, "toDate": {time.Now().UTC().Format("2006-01-02")}}
			w = suppressionRequest(f, http.MethodGet, "outbound", query.Encode(), "", secret, "")
			var listed struct{ Suppressions []suppressionEntry }
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Suppressions) != 1 || listed.Suppressions[0].Origin != "Customer" || listed.Suppressions[0].SuppressionReason != "ManualSuppression" || listed.Suppressions[0].CreatedAt == "" {
				t.Fatalf("filtered list returned %d: %s", w.Code, w.Body.String())
			}
			for _, query := range []string{"emailAddress=user%40example.test", "origin=Admin", "suppressionReason=HardBounce", "emailAddress=invalid"} {
				w = suppressionRequest(f, http.MethodGet, "outbound", query, "", secret, "")
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Suppressions) != 0 {
					t.Fatalf("filter %q returned %d: %s", query, w.Code, w.Body.String())
				}
			}
			for _, query := range []string{"count=0", "offset=-1", "count=1&COUNT=2", "unknown=value", "origin=unknown", "fromDate=not-a-date"} {
				if w := suppressionRequest(f, http.MethodGet, "outbound", query, "", secret, ""); w.Code != http.StatusUnprocessableEntity {
					t.Errorf("invalid query %q returned %d", query, w.Code)
				}
			}
			w = suppressionRequest(f, http.MethodGet, "outbound", "", "", secret, f.other)
			if mode == "open" && (w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Suppressions) != 0) {
				t.Fatalf("other environment list returned %d: %s", w.Code, w.Body.String())
			}
			if mode == "local" {
				if w := suppressionRequest(f, http.MethodPost, "outbound", "", create, f.viewer, ""); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer changed suppressions: %d", w.Code)
				}
				_, otherSecret, err := storage.IssueServiceToken(context.Background(), f.other, "other", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				w = suppressionRequest(f, http.MethodGet, "outbound", "", "", otherSecret, "")
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Suppressions) != 0 {
					t.Fatalf("other credential list returned %d: %s", w.Code, w.Body.String())
				}
			}
			remove := `{"Suppressions":[{"EmailAddress":"User@example.test"},{"EmailAddress":"missing@example.test"},{"EmailAddress":"bad"}]}`
			w = suppressionRequest(f, http.MethodDelete, "outbound", "", remove, f.writer, "")
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &changed) != nil || len(changed.Suppressions) != 3 || changed.Suppressions[0].Status != "Deleted" || changed.Suppressions[1].Status != "Deleted" || changed.Suppressions[2].Status != "Failed" {
				t.Fatalf("delete returned %d: %s", w.Code, w.Body.String())
			}
			w = suppressionRequest(f, http.MethodGet, "outbound", "", "", secret, "")
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Suppressions) != 1 || listed.Suppressions[0].EmailAddress != "other@example.test" {
				t.Fatalf("remaining list returned %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestSuppressionsAdapterBoundsAndCredentials(t *testing.T) {
	f := newValidationFixture(t, "open")
	var entries []string
	for i := 0; i < 51; i++ {
		entries = append(entries, fmt.Sprintf(`{"EmailAddress":"recipient%d@example.test"}`, i))
	}
	for _, body := range []string{
		`{"Suppressions":[]}`,
		`{"Suppressions":[` + strings.Join(entries, ",") + `]}`,
		`{"Suppressions":[{"EmailAddress":"x@example.test"}],"unknown":true}`,
		`{"Suppressions":[{"EmailAddress":"x@example.test","emailaddress":"y@example.test"}]}`,
	} {
		if w := suppressionRequest(f, http.MethodPost, "outbound", "", body, "", ""); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid input returned %d: %s", w.Code, w.Body.String())
		}
	}
	body := `{"Suppressions":[{"EmailAddress":"x@example.test"}]}`
	if w := suppressionRequest(f, http.MethodPost, "other", "", body, "", ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown stream returned %d", w.Code)
	}
	if w := suppressionRequest(f, http.MethodPost, "outbound", "", body, testToken, ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("test token changed state: %d", w.Code)
	}
	if w := suppressionRequest(f, http.MethodPost, "outbound", "", strings.Repeat("x", maxSuppressionRequestBytes+1), "", ""); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body returned %d", w.Code)
	}
	if w := suppressionRequest(f, http.MethodGet, "outbound", "", "", "", ""); !strings.Contains(w.Body.String(), `"Suppressions":[]`) {
		t.Fatalf("rejected input changed state: %s", w.Body.String())
	}
}

func TestSuppressedRecipientBlocksScopedCapture(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			body := `{"Suppressions":[{"EmailAddress":"block@example.test"},{"EmailAddress":"\"User@tag\"@example.test"}]}`
			if w := suppressionRequest(f, http.MethodPost, "outbound", "", body, f.writer, ""); w.Code != http.StatusOK {
				t.Fatalf("setup returned %d: %s", w.Code, w.Body.String())
			}
			for _, recipient := range []string{
				`"To":"block@example.test"`,
				`"To":"good@example.test","Cc":"block@EXAMPLE.test"`,
				`"To":"good@example.test","Bcc":"block@example.test"`,
				`"To":"\"User@tag\"@EXAMPLE.test"`,
			} {
				payload := `{"From":"sender@example.test",` + recipient + `,"Subject":"Synthetic","TextBody":"Body"}`
				w := f.request("/email", payload, f.writer)
				var response result
				if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != 406 {
					t.Fatalf("suppressed message returned %d: %s", w.Code, w.Body.String())
				}
			}
			f.assertEmpty(t)
			blocked := `{"From":"sender@example.test","To":"block@example.test","TextBody":"Body"}`
			if w := f.request("/email", blocked, f.writer, "true"); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" {
				t.Fatalf("validation-only request returned %d: %s", w.Code, w.Body.String())
			}
			f.assertEmpty(t)
			valid := `{"From":"sender@example.test","To":"good@example.test","TextBody":"Body"}`
			invalid := `{"From":"sender@example.test","To":"invalid","TextBody":"Body"}`
			w := f.request("/email/batch", `[`+invalid+`,`+blocked+`,`+valid+`,`+blocked+`,`+valid+`]`, f.writer)
			var results []result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 5 || results[0].ErrorCode != 300 || results[1].ErrorCode != 406 || results[2].ErrorCode != 0 || results[3].ErrorCode != 406 || results[4].ErrorCode != 0 {
				t.Fatalf("mixed batch returned %d: %s", w.Code, w.Body.String())
			}
			for _, table := range []string{"mailbox", "email_callback_jobs"} {
				var count int
				if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 2 {
					t.Fatalf("%s has %d records: %v", table, count, err)
				}
			}
			actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "test", Admin: true})
			if mode == "local" {
				actor = websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
			}
			if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "Body"}); err != nil {
				t.Fatal(err)
			}
			template := `{"From":"sender@example.test","To":"block@example.test","TemplateAlias":"welcome","TemplateModel":{}}`
			if w := f.request("/email/withTemplate", template, f.writer); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("suppressed template returned %d: %s", w.Code, w.Body.String())
			}
			if storage.CountTotal() != 2 {
				t.Fatal("suppressed template was captured")
			}
			goodTemplate := `{"From":"sender@example.test","To":"good@example.test","TemplateAlias":"welcome","TemplateModel":{}}`
			r := httptest.NewRequest(http.MethodPost, "/email/batchWithTemplates", strings.NewReader(`{"Messages":[`+goodTemplate+`,`+template+`,`+goodTemplate+`]}`))
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set("Content-Type", "application/json")
			if mode == "local" {
				r.Header.Set(tokenHeader, f.writer)
			} else {
				r.Header.Set("X-DevLab-Environment", f.env)
			}
			w = httptest.NewRecorder()
			CreateTemplateBatch(w, r)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode != 406 || results[2].ErrorCode != 0 || storage.CountTotal() != 4 {
				t.Fatalf("template batch returned %d: %s", w.Code, w.Body.String())
			}
			remove := `{"Suppressions":[{"EmailAddress":"block@example.test"}]}`
			if w := suppressionRequest(f, http.MethodDelete, "outbound", "", remove, f.writer, ""); w.Code != http.StatusOK {
				t.Fatalf("remove returned %d: %s", w.Code, w.Body.String())
			}
			if w := f.request("/email", blocked, f.writer); w.Code != http.StatusOK || storage.CountTotal() != 5 {
				t.Fatalf("capture after removal returned %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestSuppressionsAdapterStandaloneUnavailable(t *testing.T) {
	f := newValidationFixture(t, "standalone")
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		w := suppressionRequest(f, method, "outbound", "", `{"Suppressions":[{"EmailAddress":"x@example.test"}]}`, "", "")
		if w.Code != http.StatusNotImplemented {
			t.Fatalf("standalone %s returned %d: %s", method, w.Code, w.Body.String())
		}
	}
	if w := f.request("/email", validValidationMessage, ""); w.Code != http.StatusOK {
		t.Fatalf("standalone send changed: %d: %s", w.Code, w.Body.String())
	}
}
