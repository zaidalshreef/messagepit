package twilio

import (
	"context"
	"encoding/json"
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

func TestMessagingServiceSenderCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldToken, oldCallback := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TwilioAuthToken, config.TwilioWebhookURL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TwilioAuthToken, config.TwilioWebhookURL = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldToken, oldCallback
	})
	const sid = "MG0123456789abcdef0123456789abcdef"
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TwilioWebhookURL = filepath.Join(t.TempDir(), "service.db"), "", mode == "local", mode == "open", 0, ""
			setup()
			defer storage.Close()
			var environment, other, secret string
			if mode != "standalone" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic sender service")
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
					_, secret, err = storage.IssueServiceToken(ctx, environment, "synthetic", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			request := func(form url.Values) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/2010-04-01/Accounts/ACsynthetic/Messages.json", strings.NewReader(form.Encode()))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.SetBasicAuth("ACsynthetic", secret)
				}
				r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACsynthetic"})
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			for _, tc := range []struct{ name, from, status string }{
				{"sender pool", "", "accepted"},
				{"explicit sender", "+15550001111", "queued"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					form := url.Values{"To": {"+15552223333"}, "Body": {"Synthetic service message"}, "MessagingServiceSid": {sid}}
					if tc.from != "" {
						form.Set("From", tc.from)
					}
					w := request(form)
					if w.Code != http.StatusCreated {
						t.Fatalf("service request returned %d, want 201", w.Code)
					}
					var response struct {
						SID, From, Status   string
						MessagingServiceSID string `json:"messaging_service_sid"`
					}
					if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.SID == "" || response.From != tc.from || response.Status != tc.status || response.MessagingServiceSID != sid {
						t.Fatal("service response did not preserve the sender and service ID")
					}
					message, err := storage.GetSMS(response.SID)
					if err != nil {
						t.Fatal(err)
					}
					encoded, _ := json.Marshal(message)
					var saved struct{ From, MessagingServiceSID string }
					if err := json.Unmarshal(encoded, &saved); err != nil || saved.From != tc.from || saved.MessagingServiceSID != sid {
						t.Fatal("capture did not retain the service ID and actual supplied sender")
					}
				})
			}
			for _, invalid := range []string{"MGbad", "MG0123456789abcdef0123456789abcdeg"} {
				w := request(url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"synthetic"}, "MessagingServiceSid": {invalid}})
				if w.Code != http.StatusBadRequest {
					t.Errorf("invalid service SID returned %d", w.Code)
				}
			}
			for _, field := range []string{"ScheduleType", "SendAt", "ContentSid", "ContentVariables"} {
				form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {"synthetic"}, "MessagingServiceSid": {sid}}
				form.Set(field, "synthetic")
				if response := request(form); response.Code != http.StatusBadRequest {
					t.Errorf("unsupported %s returned %d", field, response.Code)
				}
			}
			if other != "" {
				visible, err := storage.ListEnvironmentSMS(environment, 0, 10)
				if err != nil || len(visible) != 2 {
					t.Fatalf("allowed environment has %d captures, want 2: %v", len(visible), err)
				}
				items, err := storage.ListEnvironmentSMS(other, 0, 10)
				if err != nil || len(items) != 0 {
					t.Fatal("service capture escaped to another environment")
				}
			}
		})
	}
}

func TestMessagingServiceCallbackLeavesUnselectedSenderEmpty(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "service-callback.db")
	t.Cleanup(func() { config.Database = oldDB })
	secret, _ := scopedCallbackSetup(t, false)
	type callback struct {
		status, from, service string
		signed                bool
	}
	events := make(chan callback, 3)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- callback{r.FormValue("MessageStatus"), r.FormValue("From"), r.FormValue("MessagingServiceSid"), validSignature(r, secret)}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := makeRequest(t, "ACsynthetic", url.Values{
		"To": {"+15552223333"}, "Body": {"synthetic"}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}, "StatusCallback": {receiver.URL + "/status"},
	}, secret)
	if response.Code != http.StatusCreated {
		t.Fatalf("service request returned %d", response.Code)
	}
	for _, expected := range []string{"queued", "sent", "delivered"} {
		select {
		case event := <-events:
			if event.status != expected || event.from != "" || event.service != "MG0123456789abcdef0123456789abcdef" || !event.signed {
				t.Errorf("callback %s had unexpected state, sender, service or signature", expected)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s callback", expected)
		}
	}
}
