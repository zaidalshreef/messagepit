package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestCapturedEmailDetailsAndDump(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			if mode == "standalone" {
				config.SendGridAPIKey, f.writer, f.viewer = "synthetic-key", "synthetic-key", "synthetic-key"
			}
			body := `{"From":"Sender <sender@example.test>","To":"one@example.test","Cc":"copy@example.test","Bcc":"blind@example.test","Subject":"Synthetic subject","TextBody":"Hello مرحبا","HtmlBody":"<p>مرحبا</p>","Tag":"synthetic-tag","Metadata":{"scenario":"registration"},"Attachments":[{"Name":"test.txt","Content":"aGk=","ContentType":"text/plain"}]}`
			created := f.request("/email", body, f.writer)
			var sent result
			if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &sent) != nil || sent.MessageID == "" {
				t.Fatalf("send failed: %d", created.Code)
			}
			fetch := func(id, endpoint, environment, secret string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodGet, "/messages/outbound/"+id+"/"+endpoint, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set(tokenHeader, secret)
				}
				r = mux.SetURLVars(r, map[string]string{"messageid": id})
				w := httptest.NewRecorder()
				if endpoint == "dump" {
					GetOutboundMessageDump(w, r)
				} else {
					GetOutboundMessageDetails(w, r)
				}
				return w
			}
			w := fetch(sent.MessageID, "details", f.env, f.viewer)
			var detail struct {
				MessageID, Subject, TextBody, HtmlBody, Body, Tag, Status string
				Sandboxed                                                 bool
				To, Cc, Bcc                                               []struct{ Email, Name string }
				Recipients, Attachments                                   []string
				Metadata                                                  map[string]string
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.MessageID != sent.MessageID || detail.Subject != "Synthetic subject" || detail.TextBody != "Hello مرحبا" || !strings.Contains(detail.HtmlBody, "مرحبا") || detail.Tag != "synthetic-tag" || detail.Metadata["scenario"] != "registration" || !detail.Sandboxed || detail.Status != "Processed" || len(detail.To) != 1 || len(detail.Cc) != 1 || len(detail.Bcc) != 1 || detail.Bcc[0].Email != "blind@example.test" || len(detail.Attachments) != 1 || detail.Attachments[0] != "test.txt" || len(detail.Recipients) != 3 {
				t.Fatalf("message details differ: HTTP %d", w.Code)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || strings.Contains(detail.Body, "blind@example.test") {
				t.Fatal("message details omitted safety headers or exposed Bcc in raw MIME")
			}
			// In an unauthenticated mode, malformed headers must still be rejected.
			previousKey := config.SendGridAPIKey
			if mode == "standalone" {
				config.SendGridAPIKey = ""
			}
			for _, values := range [][]string{{"other, POSTMARK_API_TEST"}, {"first", "second"}} {
				r := httptest.NewRequest(http.MethodGet, "/", nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if f.env != "" {
					r.Header.Set("X-DevLab-Environment", f.env)
				}
				for _, value := range values {
					r.Header.Add(tokenHeader, value)
				}
				r = mux.SetURLVars(r, map[string]string{"messageid": sent.MessageID})
				response := httptest.NewRecorder()
				GetOutboundMessageDetails(response, r)
				want := http.StatusUnauthorized
				if mode == "open" {
					want = http.StatusBadRequest
				}
				if response.Code != want || strings.Contains(response.Body.String(), "Synthetic subject") {
					t.Fatalf("malformed token header returned HTTP %d", response.Code)
				}
			}
			config.SendGridAPIKey = previousKey
			w = fetch(sent.MessageID, "dump", f.env, f.viewer)
			var dump struct{ Body string }
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &dump) != nil || dump.Body != detail.Body {
				t.Fatal("raw dump does not match the captured message")
			}
			if f.other != "" {
				secret := f.viewer
				if mode == "local" {
					_, secret, _ = storage.IssueServiceToken(context.Background(), f.other, "other viewer", access.Viewer, time.Hour)
				}
				if fetch(sent.MessageID, "details", f.other, secret).Code != http.StatusNotFound {
					t.Fatal("another environment accessed the message")
				}
			}
			if fetch("00000000-0000-4000-8000-000000000000", "details", f.env, f.viewer).Code != http.StatusNotFound || fetch("invalid", "dump", f.env, f.viewer).Code != http.StatusNotFound {
				t.Fatal("a missing or invalid message ID was accepted")
			}
			if mode != "open" && fetch(sent.MessageID, "details", f.env, "wrong").Code != http.StatusUnauthorized {
				t.Fatal("invalid read credential was accepted")
			}
			var items []storage.MessageSummary
			var err error
			if mode == "standalone" {
				items, err = storage.List(0, 0, 10)
			} else {
				items, err = storage.ListEnvironmentMessages(f.env, 0, 0, 10)
			}
			if err != nil || len(items) != 1 || items[0].Read {
				t.Fatal("read API changed the inbox read status")
			}
			if err := storage.DeleteMessages([]string{items[0].ID}); err != nil {
				t.Fatal(err)
			}
			if fetch(sent.MessageID, "dump", f.env, f.viewer).Code != http.StatusNotFound {
				t.Fatal("deleted capture remained available")
			}
		})
	}
}

func TestCapturedEmailReadFailureAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "standalone")
	message := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"synthetic-body"}`
	var first, second result
	if w := f.request("/email", message, ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &first) != nil {
		t.Fatal("first capture failed")
	}
	if w := f.request("/email", message, ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &second) != nil {
		t.Fatal("second capture failed")
	}
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r = mux.SetURLVars(r, map[string]string{"messageid": first.MessageID})
		w := httptest.NewRecorder()
		GetOutboundMessageDump(w, r)
		return w
	}
	defer func() {
		for len(outboundReadSlots) > 0 {
			<-outboundReadSlots
		}
	}()
	for range cap(outboundReadSlots) {
		outboundReadSlots <- struct{}{}
	}
	if w := request(); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "1" {
		t.Fatal("busy read was not bounded")
	}
	for range cap(outboundReadSlots) {
		<-outboundReadSlots
	}
	if w := request(); w.Code != http.StatusOK {
		t.Fatal("read did not recover after capacity was released")
	}
	var id, metadata string
	if err := f.db.QueryRow(`SELECT ID, Metadata FROM mailbox WHERE MessageID = ?`, first.MessageID+"@devlab.invalid").Scan(&id, &metadata); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = 'private-corrupt-marker' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-corrupt-marker") {
		t.Fatal("corrupt storage was not reported safely")
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = ? WHERE ID = ?`, metadata, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET MessageID = ? WHERE MessageID = ?`, first.MessageID+"@devlab.invalid", second.MessageID+"@devlab.invalid"); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "synthetic-body") {
		t.Fatal("ambiguous ID returned message content")
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET MessageID = ? WHERE ID != ?`, second.MessageID+"@devlab.invalid", id); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != http.StatusOK {
		t.Fatal("read did not recover after storage repair")
	}
}
