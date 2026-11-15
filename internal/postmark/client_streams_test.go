package postmark

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

type canceledClientStreamBody struct{ cancel context.CancelFunc }

func (body canceledClientStreamBody) Read([]byte) (int, error) {
	body.cancel()
	return 0, errors.New("synthetic interrupted upload")
}
func (canceledClientStreamBody) Close() error { return nil }

func clientStreamRequest(f validationFixture, method, id, action, query, body, secret string) *httptest.ResponseRecorder {
	path := "/message-streams"
	if id != "" {
		path += "/" + id
	}
	if action != "" {
		path += "/" + action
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
		r.Header.Set("X-DevLab-Environment", f.env)
	}
	r = mux.SetURLVars(r, map[string]string{"stream": id})
	w := httptest.NewRecorder()
	switch {
	case id == "" && method == http.MethodGet:
		ListClientEmailStreams(w, r)
	case id == "" && method == http.MethodPost:
		CreateClientEmailStream(w, r)
	case action == "archive":
		ArchiveClientEmailStream(w, r)
	case action == "unarchive":
		UnarchiveClientEmailStream(w, r)
	case method == http.MethodGet:
		GetClientEmailStream(w, r)
	default:
		UpdateClientEmailStream(w, r)
	}
	return w
}

func TestClientStreamWriteCancellation(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		ctx := context.Background()
		var cancel context.CancelFunc
		if deadline {
			ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
		} else {
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}
		defer cancel()
		r := httptest.NewRequest(http.MethodPost, "/message-streams", nil).WithContext(ctx)
		w := httptest.NewRecorder()
		rejectClientStreamWrite(w, r, ctx.Err(), true)
		if deadline && (w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "1") {
			t.Fatalf("expired request returned %d", w.Code)
		}
		if !deadline && w.Body.Len() != 0 {
			t.Fatal("canceled request wrote a response")
		}
	}
}

func TestClientStreamArchiveCanceledDuringBodyRead(t *testing.T) {
	f := newValidationFixture(t, "open")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest(http.MethodPost, "/message-streams/alerts/archive", nil).WithContext(ctx)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-DevLab-Environment", f.env)
	r.Body = canceledClientStreamBody{cancel: cancel}
	r = mux.SetURLVars(r, map[string]string{"stream": "alerts"})
	w := httptest.NewRecorder()
	ArchiveClientEmailStream(w, r)
	if ctx.Err() == nil || w.Body.Len() != 0 {
		t.Fatalf("interrupted upload received a response: %s", w.Body.String())
	}
}

func TestClientEmailStreamLifecycle(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			call := func(method, id, action, query, body, secret string) *httptest.ResponseRecorder {
				return clientStreamRequest(f, method, id, action, query, body, secret)
			}
			create := `{"ID":"alerts","Name":"Alerts","Description":"Synthetic","MessageStreamType":"Transactional"}`
			if mode == "local" && call(http.MethodPost, "", "", "", create, f.viewer).Code != http.StatusUnauthorized {
				t.Fatal("viewer created a stream")
			}
			w := call(http.MethodPost, "", "", "", create, f.writer)
			var created clientEmailStream
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.ID != "alerts" || created.ServerID <= 0 || created.Archived || created.ArchivedAt != nil || created.ExpectedPurgeDate != nil {
				t.Fatalf("create: %d %s", w.Code, w.Body.String())
			}
			requireStreamError(t, call(http.MethodPost, "", "", "", create, f.writer), 1230)
			requireStreamError(t, call(http.MethodPost, "", "", "", `{"ID":"news","Name":"News","MessageStreamType":"Broadcasts"}`, f.writer), 1221)
			w = call(http.MethodGet, "alerts", "", "", "", f.viewer)
			var detail clientEmailStream
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.ServerID != created.ServerID || detail.Name != "Alerts" {
				t.Fatalf("detail: %d %s", w.Code, w.Body.String())
			}
			w = call(http.MethodPatch, "alerts", "", "", `{"Name":"Updated"}`, f.writer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.Name != "Updated" || detail.Description != "Synthetic" {
				t.Fatalf("update: %d %s", w.Code, w.Body.String())
			}
			w = call(http.MethodPost, "alerts", "archive", "", `{}`, f.writer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || !detail.Archived || detail.ArchivedAt == nil || detail.ExpectedPurgeDate != nil {
				t.Fatalf("archive: %d %s", w.Code, w.Body.String())
			}
			archivedAt := *detail.ArchivedAt
			w = call(http.MethodPatch, "alerts", "", "", `{"Description":"Edited while archived"}`, f.writer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.ArchivedAt == nil || *detail.ArchivedAt != archivedAt {
				t.Fatalf("archive time changed: %d %s", w.Code, w.Body.String())
			}
			w = call(http.MethodGet, "", "", "IncludeArchivedStreams=false", "", f.viewer)
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"ID":"alerts"`) {
				t.Fatalf("archived list: %d %s", w.Code, w.Body.String())
			}
			w = call(http.MethodGet, "", "", "IncludeArchivedStreams=true", "", f.viewer)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ID":"alerts"`) {
				t.Fatalf("included archived list: %d %s", w.Code, w.Body.String())
			}
			w = call(http.MethodPost, "alerts", "unarchive", "", "", f.writer)
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.Archived || detail.ArchivedAt != nil {
				t.Fatalf("restore: %d %s", w.Code, w.Body.String())
			}
			requireStreamError(t, call(http.MethodPost, storage.DefaultEmailStream, "archive", "", "", f.writer), 1229)
			requireStreamError(t, call(http.MethodGet, "unknown", "", "", "", f.viewer), 1226)
		})
	}
}

func TestClientEmailStreamValidationAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "open")
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"Name":"Alerts","MessageStreamType":"Transactional"}`, 1222},
		{`{"ID":"1bad","Name":"Alerts","MessageStreamType":"Transactional"}`, 1227},
		{`{"ID":"pm-reserved","Name":"Alerts","MessageStreamType":"Transactional"}`, 1233},
		{`{"ID":"alerts","MessageStreamType":"Transactional"}`, 1223},
		{`{"ID":"alerts","Name":"Alerts","MessageStreamType":"Inbound"}`, 1221},
		{`{"ID":"alerts","Name":"Alerts","MessageStreamType":"Transactional","SubscriptionManagementConfiguration":{"UnsubscribeHandlingType":"Custom"}}`, 1239},
		{`{"ID":"alerts","Name":"Alerts","name":"Duplicate","MessageStreamType":"Transactional"}`, 402},
		{`{"ID":"alerts","Name":"Alerts","MessageStreamType":"Transactional","unknown":true}`, 300},
	} {
		w := clientStreamRequest(f, http.MethodPost, "", "", "", tc.body, "")
		requireStreamError(t, w, tc.code)
	}
	valid := `{"ID":"alerts","Name":"Alerts","MessageStreamType":"Transactional"}`
	requireStreamError(t, clientStreamRequest(f, http.MethodPost, "", "", "", valid, testToken), 300)
	if w := clientStreamRequest(f, http.MethodGet, "", "", "IncludeArchivedStreams=true&includearchivedstreams=false", "", ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("ambiguous query returned %d", w.Code)
	}
	if w := clientStreamRequest(f, http.MethodPost, "", "", "", valid, ""); w.Code != http.StatusOK {
		t.Fatalf("valid request after failures: %d %s", w.Code, w.Body.String())
	}
	if w := clientStreamRequest(f, http.MethodPatch, "alerts", "", "", `{"Deſcription":"Updated"}`, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Description":"Updated"`) {
		t.Fatalf("case-folded field was ignored: %d %s", w.Code, w.Body.String())
	}
	requireStreamError(t, clientStreamRequest(f, http.MethodPatch, "alerts", "", "", `{"MeſsageStreamType":"Broadcasts"}`, ""), 300)
	if w := clientStreamRequest(f, http.MethodPost, "alerts", "archive", "", `{"unexpected":true}`, ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("archive accepted unknown body: %d", w.Code)
	}
	if w := clientStreamRequest(f, http.MethodGet, "alerts", "", "", "", ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"Archived":true`) {
		t.Fatalf("rejected archive changed stream: %d %s", w.Code, w.Body.String())
	}
}

func TestClientStreamLegacyArchiveTimeIsNotInvented(t *testing.T) {
	f := newValidationFixture(t, "open")
	call := func(method, id, action, query, body string) *httptest.ResponseRecorder {
		return clientStreamRequest(f, method, id, action, query, body, "")
	}
	create := `{"ID":"alerts","Name":"Alerts","MessageStreamType":"Transactional"}`
	if w := call(http.MethodPost, "", "", "", create); w.Code != http.StatusOK {
		t.Fatal("create failed")
	}
	if w := call(http.MethodPost, "alerts", "archive", "", "{}"); w.Code != http.StatusOK {
		t.Fatal("archive failed")
	}
	if _, err := f.db.Exec(`UPDATE email_streams SET ArchivedAt = NULL WHERE EnvironmentID = ? AND ID = 'alerts'`, f.env); err != nil {
		t.Fatal(err)
	}
	if w := call(http.MethodGet, "", "", "", ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"ID":"alerts"`) {
		t.Fatalf("default list: %d %s", w.Code, w.Body.String())
	}
	for _, w := range []*httptest.ResponseRecorder{
		call(http.MethodGet, "alerts", "", "", ""),
		call(http.MethodGet, "", "", "IncludeArchivedStreams=true", ""),
		call(http.MethodPatch, "alerts", "", "", `{"Name":"Changed"}`),
		call(http.MethodPost, "alerts", "archive", "", "{}"),
	} {
		if w.Code != http.StatusConflict {
			t.Fatalf("unknown archive time was presented as active: %d %s", w.Code, w.Body.String())
		}
	}
	if w := call(http.MethodPost, "alerts", "unarchive", "", "{}"); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"Archived":true`) {
		t.Fatalf("restoration: %d %s", w.Code, w.Body.String())
	}
}
