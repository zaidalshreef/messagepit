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
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestRequestedTrackingCaptureAndReads(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			config.ScopedEmailCallbackPolicyFile = ""
			if mode == "standalone" {
				config.SendGridAPIKey, f.writer, f.viewer = "synthetic-key", "synthetic-key", "synthetic-key"
			}
			body := `{"From":"sender@example.test","To":"recipient@example.test","Subject":"Tracking fixture","TextBody":"https://example.test/path","HtmlBody":"<a href=\"https://example.test/path\">Link</a>","TrackOpens":true,"TrackLinks":"HtmlAndText"}`
			w := f.request("/email", body, f.writer)
			var sent result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.ErrorCode != 0 || sent.MessageID == "" {
				t.Fatalf("capture failed: HTTP %d", w.Code)
			}
			id, err := storage.FindEmailByMessageID(context.Background(), f.env, sent.MessageID+"@devlab.invalid", "postmark")
			if err != nil {
				t.Fatal(err)
			}
			captured, err := storage.ReadMessage(id)
			if err != nil || captured.Tracking == nil || captured.Tracking.Opens == nil || !*captured.Tracking.Opens || captured.Tracking.Links != "html-and-text" {
				t.Fatal("requested settings were not captured")
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || strings.TrimSpace(captured.Text) != "https://example.test/path" || strings.TrimSpace(captured.HTML) != `<a href="https://example.test/path">Link</a>` || strings.Contains(string(raw), "postmarkapp.com") {
				t.Fatal("capture modified content or added a tracking resource")
			}
			fetch := func(environment, secret string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/messages/outbound/"+sent.MessageID+"/details", nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set(tokenHeader, secret)
				}
				r = mux.SetURLVars(r, map[string]string{"messageid": sent.MessageID})
				response := httptest.NewRecorder()
				GetOutboundMessageDetails(response, r)
				return response
			}
			w = fetch(f.env, f.viewer)
			var detail struct {
				TrackOpens bool
				TrackLinks string
				Sandboxed  bool
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || !detail.TrackOpens || detail.TrackLinks != "HtmlAndText" || !detail.Sandboxed {
				t.Fatalf("message details lost requested settings: HTTP %d", w.Code)
			}
			r := httptest.NewRequest(http.MethodGet, "/messages/outbound", nil)
			r.RemoteAddr = "127.0.0.1:1234"
			if f.env != "" {
				r.Header.Set("X-DevLab-Environment", f.env)
			}
			if f.viewer != "" {
				r.Header.Set(tokenHeader, f.viewer)
			}
			w = httptest.NewRecorder()
			ListOutboundMessages(w, r)
			var listing struct {
				Messages []struct {
					TrackOpens bool
					TrackLinks string
				}
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listing) != nil || len(listing.Messages) != 1 || !listing.Messages[0].TrackOpens || listing.Messages[0].TrackLinks != "HtmlAndText" {
				t.Fatal("message list lost requested settings")
			}
			if mode == "open" && fetch(f.other, "").Code != http.StatusNotFound {
				t.Fatal("other environment accessed tracking settings")
			}
			if mode == "local" {
				if fetch(f.env, "invalid").Code != http.StatusUnauthorized || f.request("/email", body, f.viewer).Code != http.StatusUnauthorized {
					t.Fatal("viewer or invalid credential could send or read")
				}
				_, otherViewer, err := storage.IssueServiceToken(context.Background(), f.other, "other viewer", access.Viewer, time.Hour)
				if err != nil || fetch(f.other, otherViewer).Code != http.StatusNotFound {
					t.Fatal("other environment accessed tracking settings")
				}
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			if w := fetch(f.env, f.viewer); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || !detail.TrackOpens || detail.TrackLinks != "HtmlAndText" {
				t.Fatal("requested settings did not survive restart")
			}
		})
	}
}

func TestRequestedTrackingValidationAndBatch(t *testing.T) {
	f := newValidationFixture(t, "local")
	config.ScopedEmailCallbackPolicyFile = ""
	base := `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"synthetic",`
	for _, field := range []string{`"TrackLinks":"htmlonly"`, `"TrackLinks":"Other"`, `"TrackOpens":"true"`, `"TrackLinks":false`} {
		body := base + field + `}`
		if w := f.request("/email", body, f.writer); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid tracking field returned %d", w.Code)
		}
	}
	batch := `[{"From":"sender@example.test","To":"one@example.test","TextBody":"One","TrackOpens":false,"TrackLinks":"None"},{"From":"sender@example.test","To":"two@example.test","TextBody":"Two","TrackLinks":"bad"},{"From":"sender@example.test","To":"three@example.test","TextBody":"Three","TrackLinks":"TextOnly"}]`
	w := f.request("/email/batch", batch, f.writer)
	var resultItems []result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resultItems) != nil || len(resultItems) != 3 || resultItems[0].ErrorCode != 0 || resultItems[1].ErrorCode == 0 || resultItems[2].ErrorCode != 0 {
		t.Fatalf("mixed batch returned %d", w.Code)
	}
	for i, want := range map[int]string{0: "none", 2: "text-only"} {
		id, err := storage.FindEmailByMessageID(context.Background(), f.env, resultItems[i].MessageID+"@devlab.invalid", "postmark")
		if err != nil {
			t.Fatal(err)
		}
		message, err := storage.ReadMessage(id)
		if err != nil || message.Tracking == nil || message.Tracking.Links != want || i == 0 && (message.Tracking.Opens == nil || *message.Tracking.Opens) || i == 2 && message.Tracking.Opens != nil {
			t.Fatal("batch settings were not preserved per message")
		}
	}
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello", Text: "Welcome {{name}}"}); err != nil {
		t.Fatal(err)
	}
	templateBody := `{"From":"sender@example.test","To":"template@example.test","TemplateAlias":"welcome","TemplateModel":{"name":"User"},"TrackOpens":true,"TrackLinks":"HtmlOnly"}`
	w = f.request("/email/withTemplate", templateBody, f.writer)
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.ErrorCode != 0 {
		t.Fatalf("template capture returned %d", w.Code)
	}
	id, err := storage.FindEmailByMessageID(context.Background(), f.env, sent.MessageID+"@devlab.invalid", "postmark")
	if err != nil {
		t.Fatal(err)
	}
	captured, err := storage.ReadMessage(id)
	if err != nil || captured.Tracking == nil || captured.Tracking.Opens == nil || !*captured.Tracking.Opens || captured.Tracking.Links != "html-only" {
		t.Fatal("template capture lost requested settings")
	}
}

func TestRequestedTrackingFailureAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	config.ScopedEmailCallbackPolicyFile = ""
	body := `{"From":"sender@example.test","To":"recipient@example.test","Subject":"Fault","TextBody":"synthetic","TrackOpens":true,"TrackLinks":"HtmlOnly"}`
	if w := f.request("/email", body, f.writer, "true"); w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Validation-Only") != "true" || storage.CountTotal() != 0 {
		t.Fatalf("validation-only request created a capture or failed: HTTP %d", w.Code)
	}
	if _, err := f.db.Exec(`CREATE TRIGGER reject_tracking_capture BEFORE INSERT ON mailbox WHEN NEW.Subject = 'Fault' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email", body, f.writer); w.Code != http.StatusInternalServerError || storage.CountTotal() != 0 {
		t.Fatalf("storage failure was not rolled back: HTTP %d", w.Code)
	}
	if _, err := f.db.Exec(`DROP TRIGGER reject_tracking_capture`); err != nil {
		t.Fatal(err)
	}
	w := f.request("/email", body, f.writer)
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.MessageID == "" {
		t.Fatal("capture did not recover after storage failure")
	}
	id, err := storage.FindEmailByMessageID(context.Background(), f.env, sent.MessageID+"@devlab.invalid", "postmark")
	if err != nil {
		t.Fatal(err)
	}
	var original string
	if err := f.db.QueryRow(`SELECT Metadata FROM mailbox WHERE ID = ?`, id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = json_set(Metadata, '$.Tracking.links', 'private-invalid-value') WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.ReadMessage(id); err == nil || strings.Contains(err.Error(), "private-invalid-value") {
		t.Fatal("corrupt settings did not fail safely")
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = ? WHERE ID = ?`, original, id); err != nil {
		t.Fatal(err)
	}
	if message, err := storage.ReadMessage(id); err != nil || message.Tracking == nil || message.Tracking.Links != "html-only" {
		t.Fatal("repaired settings did not recover")
	}
	if err := storage.RevokeServiceToken(context.Background(), f.env, f.tokenID); err != nil {
		t.Fatal(err)
	}
	if w := f.request("/email", body, f.writer); w.Code != http.StatusUnauthorized || storage.CountTotal() != 1 {
		t.Fatal("revoked credential created a capture")
	}
}

func TestRequestedTrackingModes(t *testing.T) {
	for _, tc := range []struct{ input, stored string }{
		{"None", "none"}, {"HtmlAndText", "html-and-text"}, {"HtmlOnly", "html-only"}, {"TextOnly", "text-only"},
	} {
		tracking, err := trackingSettings(nil, tc.input)
		if err != nil || tracking == nil || tracking.Links != tc.stored || !storage.ValidEmailTracking(tracking) {
			t.Fatalf("mode %s was not preserved", tc.input)
		}
		_, output := outboundTracking(tracking)
		if output != tc.input {
			t.Fatalf("mode %s was returned as %s", tc.input, output)
		}
	}
}
