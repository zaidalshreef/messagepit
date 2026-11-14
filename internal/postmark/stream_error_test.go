package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func streamRequest(path, body, credential string, validationOnly bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(tokenHeader, credential)
	if validationOnly {
		r.Header.Set("X-DevLab-Validate-Only", "true")
	}
	w := httptest.NewRecorder()
	switch path {
	case "/email/batch":
		CreateBatch(w, r)
	case "/email/withTemplate":
		CreateTemplateMessage(w, r)
	case "/email/batchWithTemplates":
		CreateTemplateBatch(w, r)
	default:
		CreateMessage(w, r)
	}
	return w
}

func requireStreamError(t *testing.T, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	var got result
	if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.ErrorCode != code || w.Header().Get("X-PM-ApiErrorCode") != strconv.Itoa(code) || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
		t.Fatalf("wanted error %d, got HTTP %d: %s", code, w.Code, w.Body.String())
	}
}

func TestOutboundUnavailableStreamAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	base := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"Synthetic"`
	for _, field := range []string{`"other-stream"`, `"broadcasts"`, `"inbound"`, `"transactional-dev"`, `"` + strings.Repeat("a", 30) + `"`} {
		w := streamRequest("/email", base+`,"MessageStream":`+field+`}`, f.writer, false)
		requireStreamError(t, w, 1235)
	}
	for _, field := range []string{`42`, `false`, `{}`, `"bad stream"`, `"1stream"`, `"stream\nname"`, `"` + strings.Repeat("a", 31) + `"`} {
		w := streamRequest("/email", base+`,"MessageStream":`+field+`}`, f.writer, false)
		requireStreamError(t, w, 300)
	}
	w := streamRequest("/email", `{"From":"sender@example.test","To":"invalid","TextBody":"Synthetic","MessageStream":"unknown"}`, f.writer, false)
	requireStreamError(t, w, 300)
	if w := streamRequest("/email", base+`,"MessageStream":"other-stream"}`, f.viewer, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer bypassed capture authorization: %d", w.Code)
	}
	if w := streamRequest("/email", base+`,"MessageStream":"other-stream"}`, f.writer, true); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("validation-only missing stream returned %d", w.Code)
	} else {
		requireStreamError(t, w, 1235)
	}
	f.assertEmpty(t)
	for _, field := range []string{"", `,"MessageStream":""`, `,"MessageStream":null`, `,"MessageStream":"outbound"`} {
		w := streamRequest("/email", base+field+`}`, f.writer, false)
		var got result
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.ErrorCode != 0 || got.MessageID == "" {
			t.Fatalf("default outbound stream did not recover: HTTP %d %s", w.Code, w.Body.String())
		}
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 100)
	if err != nil || len(items) != 4 {
		t.Fatalf("unexpected capture count: %d, %v", len(items), err)
	}
	other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 100)
	if err != nil || len(other) != 0 {
		t.Fatalf("captures crossed environments: %d, %v", len(other), err)
	}
}

func TestOutboundUnavailableStreamInOpenAndStandaloneModes(t *testing.T) {
	for _, mode := range []string{"standalone", "open"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			body := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"Synthetic","MessageStream":"unknown"}`
			requireStreamError(t, f.request("/email", body, ""), 1235)
			f.assertEmpty(t)
			if w := f.request("/email", validValidationMessage, ""); w.Code != http.StatusOK || storage.CountTotal() != 1 {
				t.Fatalf("default stream failed after invalid input: HTTP %d count %d", w.Code, storage.CountTotal())
			}
		})
	}
}

func TestOutboundStreamBatchAndTemplateScope(t *testing.T) {
	f := newValidationFixture(t, "local")
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Body"}); err != nil {
		t.Fatal(err)
	}
	_, other, err := storage.IssueServiceToken(ctx, f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	plain := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"Synthetic"`
	batch := `[` + plain + `},` + plain + `,"MessageStream":"unknown"},` + plain + `,"MessageStream":17},` + plain + `,"MessageStream":"outbound"}]`
	w := streamRequest("/email/batch", batch, f.writer, false)
	var results []result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 4 || results[0].ErrorCode != 0 || results[1].ErrorCode != 1235 || results[2].ErrorCode != 300 || results[3].ErrorCode != 0 {
		t.Fatalf("ordered batch results differ: HTTP %d %s", w.Code, w.Body.String())
	}
	if storage.CountTotal() != 2 {
		t.Fatalf("batch captured invalid items: %d", storage.CountTotal())
	}
	template := `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateModel":{"name":"Test"}`
	w = streamRequest("/email/withTemplate", template+`,"MessageStream":"unknown"}`, f.writer, false)
	requireStreamError(t, w, 1235)
	if w := streamRequest("/email/withTemplate", template+`,"MessageStream":"unknown"}`, other, false); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("other environment template returned %d", w.Code)
	} else {
		requireStreamError(t, w, 1101)
	}
	batch = `{"Messages":[` + template + `},` + template + `,"MessageStream":"unknown"},` + template + `,"MessageStream":"outbound"}]}`
	w = streamRequest("/email/batchWithTemplates", batch, f.writer, false)
	results = nil
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode != 1235 || results[2].ErrorCode != 0 || storage.CountTotal() != 4 {
		t.Fatalf("ordered template batch results differ: HTTP %d %s", w.Code, w.Body.String())
	}
	requireStreamError(t, streamRequest("/email", plain+`,"MessageStream":"unknown"}`, other, false), 1235)
	if w := streamRequest("/email", plain+`}`, other, false); w.Code != http.StatusOK {
		t.Fatalf("other environment did not recover: %d", w.Code)
	}
	first, err := storage.ListEnvironmentMessages(f.env, 0, 0, 100)
	if err != nil || len(first) != 4 {
		t.Fatalf("first environment capture count: %d, %v", len(first), err)
	}
	second, err := storage.ListEnvironmentMessages(f.other, 0, 0, 100)
	if err != nil || len(second) != 1 {
		t.Fatalf("other environment capture count: %d, %v", len(second), err)
	}
}
