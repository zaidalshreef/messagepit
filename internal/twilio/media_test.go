package twilio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
)

func mediaRequest(f smsListFixture, account, message, media, query, credential, environment, kind string) *httptest.ResponseRecorder {
	path := "/"
	if query != "" {
		path += "?" + query
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if credential != "" {
		r.SetBasicAuth(account, credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": message, "MediaSid": media})
	w := httptest.NewRecorder()
	switch kind {
	case "list":
		ListMedia(w, r)
	case "detail":
		FetchMedia(w, r)
	default:
		FetchMediaContent(w, r)
	}
	return w
}

func TestMediaMetadataScopePagingRecoveryAndCleanup(t *testing.T) {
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
			} else if mode == "open" {
				config.TwilioAuthToken = "synthetic-signing-only"
			}
			var contacted atomic.Int64
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				contacted.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer source.Close()
			links := []string{source.URL + "/one?token=synthetic-private-query", source.URL + "/one?token=synthetic-private-query", source.URL + "/two"}
			id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{AccountSID: account, From: "sender", To: "recipient", Body: "synthetic media", MediaURLs: links})
			if err != nil {
				t.Fatal(err)
			}
			var logs callbackLogBuffer
			log := logger.Log()
			oldLevel, oldOutput := log.GetLevel(), log.Out
			log.SetOutput(&logs)
			log.SetLevel(logrus.DebugLevel)
			t.Cleanup(func() { log.SetOutput(oldOutput); log.SetLevel(oldLevel) })
			call := func(kind, targetAccount, media, query, credential, environment string) *httptest.ResponseRecorder {
				return mediaRequest(f, targetAccount, id, media, query, credential, environment, kind)
			}
			var ids []string
			for pageNumber := 0; pageNumber < 3; pageNumber++ {
				query := url.Values{"Page": {strconv.Itoa(pageNumber)}, "PageSize": {"1"}}.Encode()
				w := call("list", account, "", query, f.viewer, f.env)
				var page struct {
					Items []simulatedMedia `json:"media_list"`
					Next  *string          `json:"next_page_uri"`
					Prev  *string          `json:"previous_page_uri"`
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
					t.Fatalf("media page %d returned %d or invalid metadata", pageNumber, w.Code)
				}
				item := page.Items[0]
				if item.AccountSID != account || item.ParentSID != id || item.ContentType != nil || item.SourceURL != links[pageNumber] || !strings.HasSuffix(item.URI, "/"+item.SID+".json") {
					t.Fatal("metadata did not preserve its reference or scope")
				}
				if pageNumber < 2 {
					if page.Next == nil {
						t.Fatal("media page omitted continuation")
					}
					parsed, err := url.Parse(*page.Next)
					if err != nil || parsed.Host != "" || parsed.Scheme != "" || parsed.Path != simulatedMediaBase(account, id)+".json" || strings.Contains(*page.Next, "synthetic-private-query") {
						t.Fatal("continuation was not a safe relative URL")
					}
				} else if page.Next != nil {
					t.Fatal("last page has a continuation")
				}
				if (pageNumber == 0) != (page.Prev == nil) {
					t.Fatal("previous-page link was incorrect")
				}
				ids = append(ids, item.SID)
			}
			if ids[0] == ids[1] || ids[1] == ids[2] {
				t.Fatal("different positions did not receive distinct local IDs")
			}
			textID := f.capture(t, f.env, account, "sender", "recipient", "text only")
			if w := mediaRequest(f, account, textID, "", "", f.viewer, f.env, "list"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"media_list":[]`) {
				t.Fatal("text-only message did not return an empty media list")
			}
			for i, sid := range ids {
				w := call("detail", account, sid, "", f.viewer, f.env)
				var detail simulatedMedia
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.SID != sid || detail.SourceURL != links[i] || detail.ContentType != nil {
					t.Fatal("detail did not match the listed reference")
				}
				content := call("content", account, sid, "", f.viewer, f.env)
				if content.Code != http.StatusNotImplemented || content.Header().Get("Location") != "" || strings.Contains(content.Body.String(), "synthetic-private-query") {
					t.Fatal("content was not explicitly unavailable")
				}
			}
			for _, query := range []string{"PageSize=0", "PageSize=1001", "Page=-1", "Page=1000001", "Page=0&Page=1", "DateCreated=2024-01-01", "PageToken=secret"} {
				if w := call("list", account, "", query, f.viewer, f.env); w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "secret") {
					t.Fatal("invalid or unsupported page parameters were accepted or exposed")
				}
			}
			if w := call("detail", account, "MEmissing", "", f.viewer, f.env); w.Code != http.StatusNotFound {
				t.Fatal("unknown media ID was not rejected")
			}
			if w := call("list", "ACother", "", "", f.viewer, f.env); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-private-query") {
				t.Fatal("another account accessed media")
			}
			if mode == "local" {
				if w := call("detail", account, ids[0], "", f.foreign, f.env); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic-private-query") {
					t.Fatal("another environment accessed media")
				}
				if w := call("list", account, "", "", "wrong", f.env); w.Code != http.StatusUnauthorized {
					t.Fatal("invalid local credential was accepted")
				}
			} else if mode == "open" {
				if w := call("list", account, "", "", "", f.other); w.Code != http.StatusNotFound {
					t.Fatal("another open environment accessed media")
				}
			} else if mode == "standalone" {
				if w := call("detail", account, ids[0], "", "wrong", ""); w.Code != http.StatusForbidden {
					t.Fatal("invalid standalone credential was accepted")
				}
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			w := call("detail", account, ids[0], "", f.viewer, f.env)
			var restored simulatedMedia
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &restored) != nil || restored.SID != ids[0] || restored.SourceURL != links[0] {
				t.Fatal("media ID or reference changed after reconnect")
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			var original string
			if err := db.QueryRow(`SELECT MediaURLs FROM sms_mailbox WHERE ID = ?`, id).Scan(&original); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = 'synthetic-corrupt-private' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{"list", "detail"} {
				w := call(kind, account, ids[0], "", f.viewer, f.env)
				if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "synthetic-corrupt-private") || strings.Contains(w.Body.String(), "synthetic-private-query") {
					t.Fatal("unreadable media exposed content or did not fail")
				}
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, original, id); err != nil {
				t.Fatal(err)
			}
			if call("detail", account, ids[0], "", f.viewer, f.env).Code != http.StatusOK {
				t.Fatal("media read did not recover after repair")
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET DeclaredMediaContentTypes = 'synthetic-private-declaration-corrupt' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{"list", "detail"} {
				w := call(kind, account, ids[0], "", f.viewer, f.env)
				if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "synthetic-private-declaration-corrupt") {
					t.Fatal("corrupt declared type was exposed or accepted")
				}
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET DeclaredMediaContentTypes = '[]' WHERE ID = ?`, id); err != nil {
				t.Fatal(err)
			}
			if call("detail", account, ids[0], "", f.viewer, f.env).Code != http.StatusOK {
				t.Fatal("media declaration read did not recover after repair")
			}
			if w := deleteSMSRequest(account, id, f.writer, f.env, "127.0.0.1:1234"); w.Code != http.StatusNoContent {
				t.Fatal("message cleanup failed")
			}
			for _, kind := range []string{"list", "detail", "content"} {
				if call(kind, account, ids[0], "", f.viewer, f.env).Code != http.StatusNotFound {
					t.Fatal("deleted message still exposed media")
				}
			}
			if contacted.Load() != 0 || strings.Contains(logs.String(), "synthetic-private-query") || strings.Contains(logs.String(), "synthetic-corrupt-private") {
				t.Fatal("media URL was contacted or sensitive data entered logs")
			}
		})
	}
}
