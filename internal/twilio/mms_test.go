package twilio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func TestMediaCaptureAndValidation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldToken, oldCallback := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TwilioAuthToken, config.TwilioWebhookURL
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TwilioAuthToken, config.TwilioWebhookURL = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldToken, oldCallback
	})
	var fetched atomic.Int32
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetched.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer media.Close()
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.TwilioWebhookURL = filepath.Join(t.TempDir(), "mms.db"), "", mode == "local", mode == "open", 0, ""
			setup()
			defer storage.Close()
			var environment, other, secret string
			if mode != "standalone" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic media tests")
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
			request := func(body string, urls []string) *httptest.ResponseRecorder {
				form := url.Values{"From": {"+15550001111"}, "To": {"+15552223333"}, "Body": {body}, "MediaUrl": urls}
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
			urls := []string{media.URL + "/one.png?token=synthetic", "https://media.example.test/two.pdf"}
			checkCapture := func(body string, links []string) {
				response := request(body, links)
				if response.Code != http.StatusCreated {
					t.Errorf("media request returned %d, want 201", response.Code)
					return
				}
				var result struct {
					SID      string `json:"sid"`
					Body     string `json:"body"`
					NumMedia string `json:"num_media"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.SID == "" || result.Body != body || result.NumMedia != fmt.Sprint(len(links)) {
					t.Errorf("response did not retain the body and media count")
				}
				prefix := "SM"
				if len(links) > 0 {
					prefix = "MM"
				}
				if !regexp.MustCompile(`^` + prefix + `[0-9a-f]{32}$`).MatchString(result.SID) {
					t.Errorf("provider message SID has an invalid shape: %q", result.SID)
				}
				message, err := storage.GetSMS(result.SID)
				if err != nil {
					t.Errorf("capture could not be read: %v", err)
					return
				}
				data, err := json.Marshal(message)
				if err != nil {
					t.Fatal(err)
				}
				var captured struct {
					MediaURLs []string `json:"MediaURLs"`
				}
				if err := json.Unmarshal(data, &captured); err != nil || !reflect.DeepEqual(captured.MediaURLs, links) || message.Body != body {
					t.Errorf("stored media links or body differ")
				}
			}
			checkCapture("  Synthetic MMS\n", urls)
			checkCapture("", urls[:1])
			ten := make([]string, 10)
			for i := range ten {
				ten[i] = fmt.Sprintf("https://media.example.test/%d.png", i)
			}
			checkCapture("", ten)
			checkCapture("Text only", nil)
			if response := request("", nil); response.Code != http.StatusBadRequest {
				t.Errorf("empty message returned %d, want 400", response.Code)
			}
			eleven := append(append([]string{}, ten...), "https://media.example.test/extra.png")
			invalid := [][]string{
				{"javascript:alert(1)"},
				{"http:///missing-host"},
				{"http://example.test/" + strings.Repeat("a", 8193)},
				{""},
				eleven,
			}
			for _, links := range invalid {
				if response := request("Synthetic", links); response.Code != http.StatusBadRequest {
					t.Errorf("invalid media returned %d, want 400", response.Code)
				}
			}
			var messages []storage.SMSMessageSummary
			var err error
			if mode == "standalone" {
				messages, err = storage.ListSMS(0, 100)
			} else {
				messages, err = storage.ListEnvironmentSMS(environment, 0, 100)
				hidden, hiddenErr := storage.ListEnvironmentSMS(other, 0, 100)
				if hiddenErr != nil || len(hidden) != 0 {
					t.Error("a capture escaped into the other environment")
				}
			}
			if err != nil || len(messages) != 4 {
				t.Errorf("got %d captures after valid and invalid requests: %v", len(messages), err)
			} else {
				counts := map[int]int{}
				for _, message := range messages {
					counts[message.MediaCount]++
				}
				if !reflect.DeepEqual(counts, map[int]int{0: 1, 1: 1, 2: 1, 10: 1}) {
					t.Errorf("list media counts differ: %v", counts)
				}
			}
		})
	}
	if fetched.Load() != 0 {
		t.Error("the adapter requested an external media URL")
	}
}
