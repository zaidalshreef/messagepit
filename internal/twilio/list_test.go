package twilio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

type smsListFixture struct {
	mode, env, other, writer, viewer, viewerID, foreign string
}

func newSMSListFixture(t *testing.T, mode string) smsListFixture {
	t.Helper()
	oldDB, oldTenant, oldOpen, oldLocal, oldToken := config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.TwilioAuthToken
	t.Cleanup(func() {
		config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.TwilioAuthToken = oldDB, oldTenant, oldOpen, oldLocal, oldToken
	})
	config.Database, config.TenantID, config.OpenWorkspace, config.LocalAuth, config.TwilioAuthToken = filepath.Join(t.TempDir(), "list.db"), "", mode == "open", mode == "local", ""
	if mode == "standalone" {
		config.TwilioAuthToken = "synthetic-standalone-secret"
	}
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	f := smsListFixture{mode: mode, writer: config.TwilioAuthToken, viewer: config.TwilioAuthToken}
	if mode == "standalone" {
		return f
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic SMS list")
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range []*string{&f.env, &f.other} {
		project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", i))
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("environment was not created")
		}
		*target = envs[0].ID
	}
	if mode == "local" {
		_, f.writer, err = storage.IssueServiceToken(ctx, f.env, "writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		var viewer storage.ServiceToken
		viewer, f.viewer, err = storage.IssueServiceToken(ctx, f.env, "viewer", access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		f.viewerID = viewer.ID
		_, f.foreign, err = storage.IssueServiceToken(ctx, f.other, "other", access.Viewer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f smsListFixture) capture(t *testing.T, env, account, from, to, body string) string {
	t.Helper()
	id, err := storage.StoreTwilioSMS(context.Background(), env, nil, "", false, storage.SMSMessage{AccountSID: account, From: from, To: to, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f smsListFixture) request(account, path, credential, environment string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if credential != "" {
		r.SetBasicAuth(account, credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"AccountSid": account})
	w := httptest.NewRecorder()
	ListMessages(w, r)
	return w
}

func TestListCapturedSMSPagesAndScope(t *testing.T) {
	const account = "ACsynthetic"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newSMSListFixture(t, mode)
			want := make(map[string]bool)
			for i := 0; i < 5; i++ {
				id := f.capture(t, f.env, account, "+15550001111", "+15550002222", fmt.Sprintf("synthetic-%d", i))
				want[id] = true
			}
			f.capture(t, f.env, "ACother", "+15550001111", "+15550002222", "other-account-private")
			if mode != "standalone" {
				f.capture(t, f.other, account, "+15550001111", "+15550002222", "other-environment-private")
			}
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ?`, int64(1700000000000)); err != nil {
				t.Fatal(err)
			}
			path := "/2010-04-01/Accounts/" + account + "/Messages.json?PageSize=2"
			seen := map[string]bool{}
			for page := 0; path != ""; page++ {
				if page > 3 {
					t.Fatal("pagination did not terminate")
				}
				w := f.request(account, path, f.viewer, f.env)
				var response struct {
					Messages []twilioMessageResponse `json:"messages"`
					Next     *string                 `json:"next_page_uri"`
					Page     int                     `json:"page"`
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Page != page || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
					t.Fatalf("list page %d returned %d", page, w.Code)
				}
				for _, message := range response.Messages {
					if !want[message.SID] || seen[message.SID] || message.AccountSID != account || !strings.HasPrefix(message.Body, "synthetic-") {
						t.Fatal("list returned a duplicate, foreign or unexpected capture")
					}
					seen[message.SID] = true
				}
				if page == 0 {
					f.capture(t, f.env, account, "+15550001111", "+15550002222", "newer-after-page")
				}
				path = ""
				if response.Next != nil {
					path = *response.Next
				}
			}
			if len(seen) != len(want) {
				t.Fatalf("listed %d of %d expected captures", len(seen), len(want))
			}
			filter := "/2010-04-01/Accounts/" + account + "/Messages.json?To=" + url.QueryEscape("+15550002222") + "&From=" + url.QueryEscape("+15550009999")
			w := f.request(account, filter, f.viewer, f.env)
			var empty struct {
				Messages []twilioMessageResponse `json:"messages"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &empty) != nil || len(empty.Messages) != 0 {
				t.Fatal("sender and recipient filters were not applied")
			}
			if mode == "local" {
				w = f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json", f.foreign, f.env)
				if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "synthetic-") || !strings.Contains(w.Body.String(), "other-environment-private") {
					t.Fatal("viewer credential crossed its environment")
				}
			}
		})
	}
}

func TestListCapturedSMSRejectsInvalidPages(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	for range 3 {
		f.capture(t, f.env, account, "sender", "recipient", "private-list-marker")
	}
	base := "/2010-04-01/Accounts/" + account + "/Messages.json"
	for _, secret := range []string{"", "wrong"} {
		w := f.request(account, base, secret, f.env)
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "private-list-marker") {
			t.Fatal("invalid credential reached a message list")
		}
	}
	first := f.request(account, base+"?PageSize=1", f.viewer, f.env)
	var response struct {
		Next *string `json:"next_page_uri"`
	}
	if first.Code != http.StatusOK || json.Unmarshal(first.Body.Bytes(), &response) != nil || response.Next == nil {
		t.Fatal("first page did not provide a continuation")
	}
	continuation, err := url.Parse(*response.Next)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"PageSize=0", "PageSize=1001", "PageSize=bad", "Page=-1", "Page=1", "PageSize=1&PageSize=2", "To=a&To=b", "PageToken=bad", "DateSent=2026-01-01", "Unknown=x"} {
		w := f.request(account, base+"?"+query, f.viewer, f.env)
		if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "private-list-marker") {
			t.Errorf("invalid query %q returned %d or exposed a body", query, w.Code)
		}
	}
	for _, change := range []func(url.Values){
		func(values url.Values) { values.Set("From", "different") },
		func(values url.Values) { values.Set("PageSize", "2") },
		func(values url.Values) { values.Set("Page", "2") },
	} {
		values := continuation.Query()
		change(values)
		w := f.request(account, base+"?"+values.Encode(), f.viewer, f.env)
		if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "private-list-marker") {
			t.Fatal("changed continuation was accepted or leaked content")
		}
	}
	w := f.request(account, *response.Next, f.foreign, f.env)
	if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "private-list-marker") {
		t.Fatal("another environment accepted the continuation")
	}
}

func TestListCapturedSMSBoundsPageData(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	for range 3 {
		f.capture(t, f.env, account, "sender", "recipient", strings.Repeat("x", 1<<20))
	}
	path := "/2010-04-01/Accounts/" + account + "/Messages.json?PageSize=1000"
	for page := 0; page < 3; page++ {
		w := f.request(account, path, f.viewer, f.env)
		var response struct {
			Messages []twilioMessageResponse `json:"messages"`
			Start    int                     `json:"start"`
			End      int                     `json:"end"`
			Next     *string                 `json:"next_page_uri"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Messages) != 1 || response.Start != page || response.End != page {
			t.Fatalf("bounded page %d returned %d or incorrect offsets", page, w.Code)
		}
		if page < 2 && response.Next == nil || page == 2 && response.Next != nil {
			t.Fatal("bounded page had the wrong continuation")
		}
		if response.Next != nil {
			path = *response.Next
		}
	}
	id := f.capture(t, f.env, account, "sender", "recipient", strings.Repeat("z", 2<<20))
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	for _, body := range []string{strings.Repeat("z", 2<<20), "\x00" + strings.Repeat("z", 2<<20), strings.Repeat("م", 1<<20)} {
		if _, err := db.Exec(`UPDATE sms_mailbox SET Body = ? WHERE ID = ?`, body, id); err != nil {
			t.Fatal(err)
		}
		w := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json", f.viewer, f.env)
		if w.Code != http.StatusRequestEntityTooLarge || strings.Contains(w.Body.String(), strings.Repeat("z", 100)) {
			t.Fatal("oversized capture was exposed or not rejected")
		}
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET Body = 'small', MessagingServiceSID = ? WHERE ID = ?`, strings.Repeat("d", 2<<20), id); err != nil {
		t.Fatal(err)
	}
	w := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json", f.viewer, f.env)
	if w.Code != http.StatusRequestEntityTooLarge || strings.Contains(w.Body.String(), strings.Repeat("d", 100)) {
		t.Fatal("oversized stored metadata was exposed or not rejected")
	}
}

func TestListCapturedSMSMediaAndStorageRecovery(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	id, err := storage.StoreTwilioSMS(context.Background(), f.env, nil, "", false, storage.SMSMessage{
		AccountSID: account, From: "sender", To: "recipient", Body: "Synthetic MMS", MediaURLs: []string{"https://media.example.test/private?token=synthetic-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/2010-04-01/Accounts/" + account + "/Messages.json"
	check := func() {
		t.Helper()
		w := f.request(account, path, f.viewer, f.env)
		var page struct {
			Messages []twilioMessageResponse `json:"messages"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].SID != id || page.Messages[0].NumMedia != "1" || strings.Contains(w.Body.String(), "synthetic-secret") {
			t.Fatal("list did not preserve the media count safely")
		}
	}
	check()
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	var original string
	if err := db.QueryRow(`SELECT MediaURLs FROM sms_mailbox WHERE ID = ?`, id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, "private-corrupt-marker", id); err != nil {
		t.Fatal(err)
	}
	w := f.request(account, path, f.viewer, f.env)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-corrupt-marker") || strings.Contains(w.Body.String(), "Synthetic MMS") {
		t.Fatal("unreadable capture exposed data or did not fail")
	}
	if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, original, id); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestListCapturedSMSLargePageRechecksAllOwnership(t *testing.T) {
	f := newSMSListFixture(t, "local")
	const account = "ACsynthetic"
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 0; i < 501; i++ {
		id := fmt.Sprintf("SM%032x", i)
		if _, err := tx.Exec(`INSERT INTO sms_mailbox (ID, FromNumber, ToNumber, Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, Direction) VALUES (?, 'sender', 'recipient', 'synthetic', ?, 0, 1700000000000, '[]', '', 'outbound')`, id, account); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO message_ownership (Kind, RecordID, EnvironmentID) VALUES ('sms', ?, ?)`, id, f.env); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	w := f.request(account, "/2010-04-01/Accounts/"+account+"/Messages.json?PageSize=1000", f.viewer, f.env)
	var page struct {
		Messages []twilioMessageResponse `json:"messages"`
		Next     *string                 `json:"next_page_uri"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Messages) != 501 || page.Next != nil {
		t.Fatalf("large page returned %d or the wrong number of messages", w.Code)
	}
}
