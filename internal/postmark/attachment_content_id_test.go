package postmark

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestAttachmentContentIDCaptureAndScope(t *testing.T) {
	f := newValidationFixture(t, "local")
	body := `{"From":"sender@example.test","To":"to@example.test","Subject":"Synthetic","TextBody":"Test","HtmlBody":"<img src=\"cid:logo-1\">","Attachments":[{"Name":"report.txt","Content":"cmVwb3J0","ContentType":"text/plain","ContentID":"report-1"},{"Name":"logo.dat","Content":"bG9nbw==","ContentType":"application/octet-stream","ContentID":"cid:logo-1"}]}`
	if w := f.request("/email", body, f.viewer); w.Code != http.StatusUnauthorized {
		t.Fatalf("viewer captured an attachment: %d", w.Code)
	}
	w := f.request("/email", body, f.writer)
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.MessageID == "" {
		t.Fatalf("attachment capture returned %d: %s", w.Code, w.Body.String())
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 100)
	if err != nil || len(items) != 1 {
		t.Fatalf("capture count %d: %v", len(items), err)
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || len(message.Inline) != 1 || message.Inline[0].ContentID != "logo-1" {
		t.Fatalf("attachment or inline content ID changed: %#v, %v", message, err)
	}
	reportPartID := ""
	for _, attachment := range message.Attachments {
		if attachment.FileName == "report.txt" && attachment.ContentID == "report-1" {
			reportPartID = attachment.PartID
		}
	}
	if reportPartID == "" {
		t.Fatal("bare content ID was not kept as a regular attachment")
	}
	for _, item := range []struct {
		partID string
		want   string
	}{{reportPartID, "report"}, {message.Inline[0].PartID, "logo"}} {
		part, err := storage.GetAttachmentPart(items[0].ID, item.partID)
		if err != nil || !bytes.Equal(part.Content, []byte(item.want)) {
			t.Fatalf("attachment bytes changed: %v", err)
		}
	}
	raw, err := storage.GetMessageRaw(items[0].ID)
	if err != nil || !bytes.Contains(raw, []byte("Content-ID: <report-1>")) || !bytes.Contains(raw, []byte("Content-ID: <logo-1>")) || !bytes.Contains(raw, []byte("Content-Disposition: attachment;")) || !bytes.Contains(raw, []byte("Content-Disposition: inline;")) {
		t.Fatal("captured MIME lost attachment identity or disposition")
	}
	read := func(path string, handler http.HandlerFunc, vars map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set(tokenHeader, f.viewer)
		r = mux.SetURLVars(r, vars)
		response := httptest.NewRecorder()
		handler(response, r)
		return response
	}
	detail := read("/messages/outbound/"+sent.MessageID+"/details", GetOutboundMessageDetails, map[string]string{"messageid": sent.MessageID})
	var detailResult struct{ Attachments []string }
	if detail.Code != http.StatusOK || json.Unmarshal(detail.Body.Bytes(), &detailResult) != nil {
		t.Fatalf("attachment details returned %d", detail.Code)
	}
	listing := read("/messages/outbound?count=10&offset=0", ListOutboundMessages, nil)
	var listResult struct {
		Messages []struct{ Attachments []string }
	}
	if listing.Code != http.StatusOK || json.Unmarshal(listing.Body.Bytes(), &listResult) != nil || len(listResult.Messages) != 1 {
		t.Fatalf("attachment search returned %d", listing.Code)
	}
	for endpoint, names := range map[string][]string{"details": detailResult.Attachments, "search": listResult.Messages[0].Attachments} {
		if !slices.Contains(names, "report.txt") {
			t.Fatalf("%s omitted the regular attachment", endpoint)
		}
		t.Logf("%s attachment names: %v", endpoint, names)
	}
	_, other, err := storage.IssueServiceToken(context.Background(), f.other, "other viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/messages/outbound/"+sent.MessageID+"/details", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set(tokenHeader, other)
	r = mux.SetURLVars(r, map[string]string{"messageid": sent.MessageID})
	response := httptest.NewRecorder()
	GetOutboundMessageDetails(response, r)
	if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "report-1") {
		t.Fatalf("attachment details crossed environments: %d", response.Code)
	}
}

func TestAttachmentContentIDValidationAndBatches(t *testing.T) {
	f := newValidationFixture(t, "local")
	prefix := `{"From":"sender@example.test","To":"to@example.test","TextBody":"Synthetic","Attachments":[{"Name":"a.txt","Content":"YQ==","ContentType":"text/plain","ContentID":`
	suffix := `}]}`
	valid := prefix + `"report-1"` + suffix
	inline := prefix + `"cid:logo-1"` + suffix
	for _, id := range []string{`"cid:"`, `"bad id"`, `"cid:<bad>"`, `"cid:bad\nname"`, `"cid:علي"`, `"اسم"`} {
		w := f.request("/email", prefix+id+suffix, f.writer)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid content ID %s returned %d", id, w.Code)
		}
	}
	f.assertEmpty(t)
	batch := `[` + valid + `,` + prefix + `"cid:علي"` + suffix + `,` + inline + `]`
	w := f.request("/email/batch", batch, f.writer)
	var results []result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode == 0 || results[2].ErrorCode != 0 || storage.CountTotal() != 2 {
		t.Fatalf("mixed attachment batch did not recover: %d %s", w.Code, w.Body.String())
	}
	ctx := context.Background()
	actor := websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "Synthetic"}); err != nil {
		t.Fatal(err)
	}
	templated := `{"From":"sender@example.test","To":"to@example.test","TemplateAlias":"welcome","TemplateModel":{},"Attachments":[{"Name":"a.txt","Content":"YQ==","ContentType":"text/plain","ContentID":`
	batch = `{"Messages":[` + templated + `"report-1"` + suffix + `,` + templated + `"cid:علي"` + suffix + `,` + templated + `"cid:logo-1"` + suffix + `]}`
	w = streamRequest("/email/batchWithTemplates", batch, f.writer, false)
	results = nil
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode == 0 || results[2].ErrorCode != 0 || storage.CountTotal() != 4 {
		t.Fatalf("template attachment batch did not recover: %d %s", w.Code, w.Body.String())
	}
}
