package twilio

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

func deleteMediaRequest(account, message, media, query, credential, environment string) *httptest.ResponseRecorder {
	path := "/"
	if query != "" {
		path += "?" + query
	}
	r := httptest.NewRequest(http.MethodDelete, path, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if credential != "" {
		r.SetBasicAuth(account, credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": message, "MediaSid": media})
	w := httptest.NewRecorder()
	DeleteMedia(w, r)
	return w
}

func listedMedia(t *testing.T, f smsListFixture, account, message, query string) []simulatedMedia {
	t.Helper()
	w := mediaRequest(f, account, message, "", query, f.viewer, f.env, "list")
	var page struct {
		Items []simulatedMedia `json:"media_list"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil {
		t.Fatalf("media list returned %d or invalid JSON", w.Code)
	}
	return page.Items
}

func TestDeleteMediaScopeStableIDsAndRecovery(t *testing.T) {
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "standalone-anonymous", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixtureMode := mode
			if mode == "standalone-anonymous" {
				fixtureMode = "standalone"
			}
			f := newSMSListFixture(t, fixtureMode)
			if mode == "standalone-anonymous" {
				config.TwilioAuthToken, f.writer, f.viewer = "", "", ""
			}
			links := []string{"https://example.test/repeated?token=synthetic-private", "https://example.test/repeated?token=synthetic-private", "https://example.test/third"}
			id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{
				AccountSID: account, From: "sender", To: "recipient", Body: strings.Repeat("a", 300), MediaURLs: links,
			})
			if err != nil {
				t.Fatal(err)
			}
			original := listedMedia(t, f, account, id, "")
			if len(original) != 3 || original[0].SID == original[1].SID {
				t.Fatal("capture did not retain three distinct references")
			}
			remove := func(pathAccount, message, media, query, credential, environment string) *httptest.ResponseRecorder {
				return deleteMediaRequest(pathAccount, message, media, query, credential, environment)
			}
			if w := remove("ACother", id, original[1].SID, "", f.writer, f.env); w.Code != http.StatusNotFound {
				t.Fatalf("other account returned %d", w.Code)
			}
			if w := remove(account, id, "MEmissing", "", f.writer, f.env); w.Code != http.StatusNotFound {
				t.Fatalf("missing media returned %d", w.Code)
			}
			if w := remove(account, id, original[1].SID, "private=synthetic-private", f.writer, f.env); w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "synthetic-private") {
				t.Fatal("query parameters were accepted or disclosed")
			}
			switch mode {
			case "standalone":
				if w := remove(account, id, original[1].SID, "", "wrong", ""); w.Code != http.StatusForbidden {
					t.Fatalf("wrong credential returned %d", w.Code)
				}
			case "open":
				if w := remove(account, id, original[1].SID, "", "", f.other); w.Code != http.StatusNotFound {
					t.Fatalf("other environment returned %d", w.Code)
				}
			case "local":
				if w := remove(account, id, original[1].SID, "", f.viewer, f.env); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer deletion returned %d", w.Code)
				}
				_, foreign, err := storage.IssueServiceToken(context.Background(), f.other, "foreign writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if w := remove(account, id, original[1].SID, "", foreign, f.env); w.Code != http.StatusNotFound {
					t.Fatalf("foreign writer returned %d", w.Code)
				}
				revoked, revokedSecret, err := storage.IssueServiceToken(context.Background(), f.env, "revoked writer", access.Developer, time.Hour)
				if err != nil || storage.RevokeServiceToken(context.Background(), f.env, revoked.ID) != nil {
					t.Fatal("unable to prepare a revoked writer")
				}
				if w := remove(account, id, original[1].SID, "", revokedSecret, f.env); w.Code != http.StatusUnauthorized {
					t.Fatalf("revoked writer returned %d", w.Code)
				}
			}
			w := remove(account, id, original[1].SID, "", f.writer, f.env)
			if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatalf("valid deletion returned %d or invalid headers", w.Code)
			}
			items := listedMedia(t, f, account, id, "")
			if len(items) != 2 || items[0].SID != original[0].SID || items[1].SID != original[2].SID || items[0].SourceURL != links[0] || items[1].SourceURL != links[2] {
				t.Fatal("surviving references changed identity or order")
			}
			page := listedMedia(t, f, account, id, "PageSize=1&Page=1")
			if len(page) != 1 || page[0].SID != original[2].SID {
				t.Fatal("pagination did not follow the compact active list")
			}
			for _, kind := range []string{"detail", "content"} {
				if got := mediaRequest(f, account, id, original[1].SID, "", f.viewer, f.env, kind); got.Code != http.StatusNotFound {
					t.Fatalf("deleted %s returned %d", kind, got.Code)
				}
			}
			message, err := storage.GetSMS(id)
			if err != nil || len(message.MediaURLs) != 2 || CapturedSMSSegmentCount(message) != 1 {
				t.Fatal("parent capture or its original segment estimate changed")
			}
			fetched := fetchSMSBodyForLimitTest(f, id, f.viewer)
			var detail twilioMessageResponse
			if fetched.Code != http.StatusOK || json.Unmarshal(fetched.Body.Bytes(), &detail) != nil || detail.NumMedia != "2" || detail.NumSegments != "1" {
				t.Fatal("message fetch did not reflect the remaining references")
			}
			list := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json", f.viewer, f.env)
			var messages struct {
				Items []twilioMessageResponse `json:"messages"`
			}
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &messages) != nil || len(messages.Items) != 1 || messages.Items[0].NumMedia != "2" || messages.Items[0].NumSegments != "1" {
				t.Fatal("message list did not reflect the remaining references")
			}
			var summaries []storage.SMSMessageSummary
			if f.env == "" {
				summaries, err = storage.ListSMS(0, 10)
			} else {
				summaries, err = storage.ListEnvironmentSMS(f.env, 0, 10)
			}
			if err != nil || len(summaries) != 1 || summaries[0].MediaCount != 2 {
				t.Fatal("native inbox summary did not reflect the remaining references")
			}
			if w := remove(account, id, original[1].SID, "", f.writer, f.env); w.Code != http.StatusNotFound {
				t.Fatalf("repeat deletion returned %d", w.Code)
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			items = listedMedia(t, f, account, id, "")
			if len(items) != 2 || items[0].SID != original[0].SID || items[1].SID != original[2].SID {
				t.Fatal("surviving media IDs changed after database reopen")
			}
			for _, media := range items {
				if w := remove(account, id, media.SID, "", f.writer, f.env); w.Code != http.StatusNoContent {
					t.Fatalf("remaining media deletion returned %d", w.Code)
				}
			}
			message, err = storage.GetSMS(id)
			if err != nil || len(message.MediaURLs) != 0 || CapturedSMSSegmentCount(message) != 1 {
				t.Fatal("removing all references changed the message or historical estimate")
			}
		})
	}
}

func TestDeleteMediaConcurrentRequests(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{
		AccountSID: account, From: "sender", To: "recipient", Body: "synthetic", MediaURLs: []string{"https://example.test/one", "https://example.test/two", "https://example.test/three"},
	})
	if err != nil {
		t.Fatal(err)
	}
	media := listedMedia(t, f, account, id, "")
	if len(media) != 3 {
		t.Fatal("missing initial media")
	}
	removeTogether := func(first, second string) []int {
		t.Helper()
		start := make(chan struct{})
		results := make(chan int, 2)
		for _, sid := range []string{first, second} {
			go func() {
				<-start
				results <- deleteMediaRequest(account, id, sid, "", f.writer, f.env).Code
			}()
		}
		close(start)
		return []int{<-results, <-results}
	}
	statuses := removeTogether(media[0].SID, media[1].SID)
	if statuses[0] != http.StatusNoContent || statuses[1] != http.StatusNoContent {
		t.Fatalf("independent concurrent deletions returned %v", statuses)
	}
	items := listedMedia(t, f, account, id, "")
	if len(items) != 1 || items[0].SID != media[2].SID {
		t.Fatal("concurrent deletions lost or moved another reference")
	}
	statuses = removeTogether(media[2].SID, media[2].SID)
	if !((statuses[0] == http.StatusNoContent && statuses[1] == http.StatusNotFound) || (statuses[1] == http.StatusNoContent && statuses[0] == http.StatusNotFound)) {
		t.Fatalf("duplicate concurrent deletions returned %v", statuses)
	}
}

func TestDeleteMediaWaitsForPendingIncomingCallback(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{
		AccountSID: account, From: "sender", To: "recipient", Body: "synthetic", MediaURLs: []string{"https://example.test/one", "https://example.test/private?token=synthetic-secret", "https://example.test/three"},
	})
	if err != nil {
		t.Fatal(err)
	}
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	if _, err := db.Exec(`UPDATE sms_mailbox SET Direction = 'inbound', DeclaredMediaContentTypes = '["image/png","audio/mpeg","image/jpeg"]' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sms_callback_jobs (RecordID, EnvironmentID, TokenID, CallbackURL, Events, Step, Attempt, DelayMS, NextAt) VALUES (?, ?, '', 'http://127.0.0.1/status', '[]', 0, 0, 0, 0)`, id, f.env); err != nil {
		t.Fatal(err)
	}
	media := listedMedia(t, f, account, id, "")
	if len(media) != 3 {
		t.Fatal("incoming media was not readable")
	}
	w := deleteMediaRequest(account, id, media[1].SID, "", f.writer, f.env)
	if w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "synthetic-secret") {
		t.Fatalf("pending incoming callback returned %d or exposed the reference", w.Code)
	}
	if len(listedMedia(t, f, account, id, "")) != 3 {
		t.Fatal("conflict changed the captured reference")
	}
	if _, err := db.Exec(`DELETE FROM sms_callback_jobs WHERE RecordID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if w := deleteMediaRequest(account, id, media[1].SID, "", f.writer, f.env); w.Code != http.StatusNoContent {
		t.Fatalf("deletion after callback completion returned %d", w.Code)
	}
	remaining := listedMedia(t, f, account, id, "")
	if len(remaining) != 2 || remaining[0].SID != media[0].SID || remaining[1].SID != media[2].SID || remaining[0].DeclaredContentType == nil || *remaining[0].DeclaredContentType != "image/png" || remaining[1].DeclaredContentType == nil || *remaining[1].DeclaredContentType != "image/jpeg" {
		t.Fatal("incoming references or declarations lost their alignment")
	}
}
