package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestOutboundSummaryDeduplicatesOnlyTheSamePart(t *testing.T) {
	message := &storage.Message{
		Attachments: []storage.Attachment{{PartID: "1", FileName: "same.dat"}, {PartID: "2", FileName: "same.dat"}, {FileName: "missing-id.dat"}},
		Inline:      []storage.Attachment{{PartID: "2", FileName: "same.dat"}, {PartID: "3", FileName: "other.dat"}, {FileName: "missing-id.dat"}},
	}
	got := summarizeOutbound(message, "synthetic").Attachments
	want := []string{"same.dat", "same.dat", "missing-id.dat", "other.dat", "missing-id.dat"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong attachment identities: got %q, want %q", got, want)
	}
}

func TestOutboundAttachmentNamesRemainScopedAndDistinct(t *testing.T) {
	f := newValidationFixture(t, "local")
	body := `{"From":"sender@example.test","To":"to@example.test","HtmlBody":"<img src=\"cid:first\"><img src=\"cid:second\">","Attachments":[{"Name":"same.dat","Content":"YQ==","ContentType":"application/octet-stream","ContentID":"cid:first"},{"Name":"same.dat","Content":"Yg==","ContentType":"application/octet-stream","ContentID":"cid:second"},{"Name":"same.dat","Content":"Yw==","ContentType":"application/octet-stream"}]}`
	created := f.request("/email", body, f.writer)
	var sent result
	if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &sent) != nil || sent.MessageID == "" {
		t.Fatalf("capture returned %d", created.Code)
	}
	request := func(path, secret string, handler http.HandlerFunc, vars map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set(tokenHeader, secret)
		r = mux.SetURLVars(r, vars)
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	detailsPath := "/messages/outbound/" + sent.MessageID + "/details"
	vars := map[string]string{"messageid": sent.MessageID}
	w := request(detailsPath, f.viewer, GetOutboundMessageDetails, vars)
	var details struct{ Attachments []string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &details) != nil || !reflect.DeepEqual(details.Attachments, []string{"same.dat", "same.dat", "same.dat"}) {
		t.Fatalf("detail attachment names differ: HTTP %d %s", w.Code, w.Body.String())
	}
	searchPath := "/messages/outbound?count=10&offset=0"
	w = request(searchPath, f.viewer, ListOutboundMessages, nil)
	var search struct {
		Messages []struct{ Attachments []string }
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &search) != nil || len(search.Messages) != 1 || !reflect.DeepEqual(search.Messages[0].Attachments, details.Attachments) {
		t.Fatalf("search attachment names differ: HTTP %d %s", w.Code, w.Body.String())
	}
	_, other, err := storage.IssueServiceToken(context.Background(), f.other, "other viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w := request(detailsPath, other, GetOutboundMessageDetails, vars); w.Code != http.StatusNotFound {
		t.Fatalf("detail crossed environments: %d", w.Code)
	}
	w = request(searchPath, other, ListOutboundMessages, nil)
	search.Messages = nil
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &search) != nil || len(search.Messages) != 0 {
		t.Fatalf("search crossed environments: %d", w.Code)
	}
	if w := request(detailsPath, "invalid", GetOutboundMessageDetails, vars); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid credential read details: %d", w.Code)
	}
	if w := request(detailsPath, f.viewer, GetOutboundMessageDetails, vars); w.Code != http.StatusOK {
		t.Fatalf("authorized read did not recover: %d", w.Code)
	}
}
