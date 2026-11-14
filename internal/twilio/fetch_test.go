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

func TestFetchCapturedMessageRespectsScopeAndSimulation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldToken, oldCallback, oldDelay := config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.TwilioAuthToken, config.TwilioWebhookURL, config.TwilioCallbackDelay = oldToken, oldCallback, oldDelay
	})
	const account = "AC00000000000000000000000000000001"
	const secret = "synthetic-standalone-secret"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "fetch.db"), "", mode == "local", mode == "open", 0
			config.TwilioWebhookURL, config.TwilioCallbackDelay = "", time.Hour
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, other, writer, viewer, foreign string
			if mode == "standalone" {
				config.TwilioAuthToken, writer, viewer = secret, secret, secret
			} else {
				group, err := storage.CreateGroup(ctx, "Synthetic Twilio fetch")
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"Allowed", "Other"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatalf("environment: %v", err)
					}
					if name == "Allowed" {
						environment = envs[0].ID
					} else {
						other = envs[0].ID
					}
				}
				if mode == "local" {
					_, writer, err = storage.IssueServiceToken(ctx, environment, "writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					_, viewer, err = storage.IssueServiceToken(ctx, environment, "viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
					_, foreign, err = storage.IssueServiceToken(ctx, other, "other viewer", access.Viewer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			call := func(method, pathAccount, id, credential, requestedEnv, remote string, form url.Values) *httptest.ResponseRecorder {
				t.Helper()
				path := fmt.Sprintf("/2010-04-01/Accounts/%s/Messages", pathAccount)
				var body string
				if method == http.MethodPost {
					path += ".json"
					body = form.Encode()
				} else {
					path += "/" + id + ".json"
				}
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				r.RemoteAddr = remote
				if method == http.MethodPost {
					r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}
				if credential != "" {
					r.SetBasicAuth(pathAccount, credential)
				}
				if requestedEnv != "" {
					r.Header.Set("X-DevLab-Environment", requestedEnv)
				}
				r = mux.SetURLVars(r, map[string]string{"AccountSid": pathAccount, "MessageSid": id})
				w := httptest.NewRecorder()
				if method == http.MethodPost {
					CreateMessage(w, r)
				} else {
					FetchMessage(w, r)
				}
				return w
			}
			loopback := "127.0.0.1:1234"
			form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"synthetic private body"}, "MediaUrl": {"https://media.example.test/private?token=synthetic"}}
			created := call(http.MethodPost, account, "", writer, environment, loopback, form)
			var sent twilioMessageResponse
			if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &sent) != nil {
				t.Fatalf("capture returned %d", created.Code)
			}
			if sent.DateSent != nil || !strings.Contains(created.Body.String(), `"date_sent":null`) {
				t.Fatal("new capture reported a send time before its simulated sent state")
			}
			var found []storage.SMSMessageSummary
			var total int
			var searchErr error
			if mode == "standalone" {
				found, total, searchErr = storage.SearchSMS(sent.SID, 0, 10)
			} else {
				found, total, searchErr = storage.SearchEnvironmentSMS(environment, sent.SID, 0, 10)
				otherResults, _, err := storage.SearchEnvironmentSMS(other, sent.SID, 0, 10)
				if err != nil || len(otherResults) != 0 {
					t.Fatal("message SID search reached another environment")
				}
			}
			if searchErr != nil || total != 1 || len(found) != 1 || found[0].ID != sent.SID {
				t.Fatal("message SID search did not find the capture")
			}
			get := func(pathAccount, credential, requestedEnv, remote string) *httptest.ResponseRecorder {
				return call(http.MethodGet, pathAccount, sent.SID, credential, requestedEnv, remote, nil)
			}
			check := func(expected string) {
				t.Helper()
				response := get(account, viewer, environment, loopback)
				var message twilioMessageResponse
				if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &message) != nil || message.SID != sent.SID || message.AccountSID != account || message.Body != "synthetic private body" || message.NumMedia != "1" || message.Status != expected {
					t.Fatalf("fetch returned status %d with incorrect capture or simulated state, want %s", response.Code, expected)
				}
				if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-MIM-DevLab-Simulation") != "true" || strings.Contains(response.Body.String(), "media.example.test") {
					t.Fatal("fetch leaked media URLs or omitted response safety headers")
				}
				if expected == "queued" {
					if message.DateSent != nil || !strings.Contains(response.Body.String(), `"date_sent":null`) {
						t.Fatal("queued capture reported a send time")
					}
				} else {
					created, err := time.Parse(time.RFC1123Z, message.DateCreated)
					if err != nil || message.DateSent == nil || *message.DateSent != created.Add(time.Hour).Format(time.RFC1123Z) {
						t.Fatal("fetch did not report the simulated send time")
					}
				}
			}
			check("queued")
			db := openFetchFixtureDB(t, config.Database, 5*time.Second)
			defer db.Close()
			for _, tc := range []struct {
				age  time.Duration
				want string
			}{{90 * time.Minute, "sent"}, {3 * time.Hour, "delivered"}} {
				if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, time.Now().Add(-tc.age).UnixMilli(), sent.SID); err != nil {
					t.Fatal(err)
				}
				check(tc.want)
			}
			var originalMedia string
			if err := db.QueryRow(`SELECT MediaURLs FROM sms_mailbox WHERE ID = ?`, sent.SID).Scan(&originalMedia); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, `private-corrupt-marker`, sent.SID); err != nil {
				t.Fatal(err)
			}
			if w := get(account, viewer, environment, loopback); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private-corrupt-marker") || strings.Contains(w.Body.String(), "synthetic private body") {
				t.Fatalf("unreadable capture returned %d or exposed content", w.Code)
			}
			if _, err := db.Exec(`UPDATE sms_mailbox SET MediaURLs = ? WHERE ID = ?`, originalMedia, sent.SID); err != nil {
				t.Fatal(err)
			}
			check("delivered")
			if w := get("AC00000000000000000000000000000002", viewer, environment, loopback); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic private body") {
				t.Errorf("wrong account fetch returned %d or exposed content", w.Code)
			}
			if mode == "open" {
				if w := get(account, "", other, loopback); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic private body") {
					t.Errorf("other environment fetch returned %d or exposed content", w.Code)
				}
			} else {
				if w := get(account, "wrong-secret", environment, loopback); w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
					t.Errorf("invalid credential returned %d", w.Code)
				}
			}
			if mode == "local" {
				if w := get(account, foreign, environment, loopback); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic private body") {
					t.Errorf("foreign viewer returned %d or exposed content", w.Code)
				}
				if w := get(account, viewer, other, "192.0.2.10:1234"); w.Code != http.StatusUnauthorized {
					t.Errorf("remote plaintext credential returned %d", w.Code)
				}
				viewerToken, err := storage.AuthenticateServiceToken(ctx, viewer)
				if err != nil || storage.RevokeServiceToken(ctx, environment, viewerToken.ID) != nil {
					t.Fatal("could not revoke synthetic viewer")
				}
				if w := get(account, viewer, environment, loopback); w.Code != http.StatusUnauthorized {
					t.Errorf("revoked viewer returned %d", w.Code)
				}
			}
			if stored, err := storage.GetSMS(sent.SID); err != nil || stored.Read {
				t.Fatal("provider fetch marked the capture as read")
			}
			if mode == "standalone" {
				if err := storage.DeleteSMS(sent.SID); err != nil {
					t.Fatal(err)
				}
			} else if err := storage.DeleteEnvironmentRecord(ctx, "sms", sent.SID, environment); err != nil {
				t.Fatal(err)
			}
			if w := get(account, writer, environment, loopback); w.Code != http.StatusNotFound {
				t.Errorf("deleted capture returned %d", w.Code)
			}
		})
	}
}

func TestFetchReportsServiceAndFailureScenarios(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldDelay, oldWebhook := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay, config.TwilioWebhookURL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay, config.TwilioWebhookURL = oldDB, oldTenant, oldLocal, oldOpen, oldDelay, oldWebhook
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "scenarios.db"), "", false, false
	config.TwilioCallbackDelay, config.TwilioWebhookURL = time.Hour, ""
	setup()
	defer storage.Close()
	const account = "ACsynthetic"
	request := func(id string) twilioMessageResponse {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = mux.SetURLVars(r, map[string]string{"AccountSid": account, "MessageSid": id})
		w := httptest.NewRecorder()
		FetchMessage(w, r)
		var response twilioMessageResponse
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
			t.Fatalf("scenario fetch returned %d", w.Code)
		}
		return response
	}
	service := makeRequest(t, account, url.Values{"To": {"+15552223333"}, "Body": {"synthetic"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}}, "")
	var sent twilioMessageResponse
	if service.Code != http.StatusCreated || json.Unmarshal(service.Body.Bytes(), &sent) != nil {
		t.Fatal("service capture failed")
	}
	if got := request(sent.SID); got.Status != "accepted" || got.From != nil {
		t.Fatal("service fetch did not retain its initial unselected sender")
	}
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	for _, tc := range []struct {
		age  time.Duration
		want string
	}{{90 * time.Minute, "queued"}, {150 * time.Minute, "sent"}, {4 * time.Hour, "delivered"}} {
		if _, err := db.Exec(`UPDATE sms_mailbox SET Created = ? WHERE ID = ?`, time.Now().Add(-tc.age).UnixMilli(), sent.SID); err != nil {
			t.Fatal(err)
		}
		if got := request(sent.SID); got.Status != tc.want || got.From != nil {
			t.Fatalf("service simulation returned %q, want %q", got.Status, tc.want)
		}
	}
	failure := makeRequest(t, account, url.Values{"From": {"+15550001111"}, "To": {"+15005550011"}, "Body": {"synthetic"}}, "")
	if failure.Code != http.StatusCreated || json.Unmarshal(failure.Body.Bytes(), &sent) != nil {
		t.Fatal("failure scenario capture failed")
	}
	config.TwilioCallbackDelay = 0
	if got := request(sent.SID); got.Status != "undelivered" || got.ErrorCode != float64(30003) || got.ErrorMessage == nil {
		t.Fatal("failure scenario did not return its simulated terminal status and code")
	}
	legacy, err := storage.StoreSMS("+15550001111", "+15552223333", "synthetic legacy", account)
	if err != nil {
		t.Fatal(err)
	}
	if got := request(legacy); got.SID != legacy || got.Body != "synthetic legacy" {
		t.Fatal("fetch could not read an earlier short-ID capture")
	}
}
