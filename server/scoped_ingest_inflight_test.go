package server

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/oursms"
	"github.com/coreydaley/messagepit/internal/postmark"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/gorilla/mux"
)

type pausedCaptureBody struct {
	reader  io.Reader
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (body *pausedCaptureBody) Read(p []byte) (int, error) {
	body.once.Do(func() {
		close(body.entered)
		<-body.release
	})
	return body.reader.Read(p)
}

// Authentication happens before the first body read, so this pauses a request
// after authentication while a second connection changes its credential.
func TestScopedHTTPIngestRechecksCredentialBeforeCapture(t *testing.T) {
	oldDB, oldTenant, oldWAL := config.Database, config.TenantID, config.DisableWAL
	oldLocal, oldOpen, oldMax := config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableWAL = oldDB, oldTenant, oldWAL
		config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "inflight.db"))
	config.TenantID, config.DisableWAL, config.LocalAuth, config.OpenWorkspace = "", false, true, false
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "In-flight capture")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"Visible", "Other"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("project environments: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	otherDB, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer otherDB.Close()
	type adapter struct {
		name, path, body, contentType string
		handler                       http.HandlerFunc
		basic                         bool
		want                          int
		accepted                      int
		count                         func(string) (int, error)
	}
	adapters := []adapter{
		{"sendgrid", "/v3/mail/send", `{"from":{"email":"sender@example.test"},"subject":"Synthetic","personalizations":[{"to":[{"email":"qa@example.test"}]}],"content":[{"type":"text/plain","value":"synthetic body"}]}`, "application/json", sendgrid.CreateMessage, false, http.StatusAccepted, 1, func(env string) (int, error) {
			items, err := storage.ListEnvironmentMessages(env, 0, 0, 100)
			return len(items), err
		}},
		{"mailgun", "/v3/example.test/messages", "--test\r\nContent-Disposition: form-data; name=\"from\"\r\n\r\nsender@example.test\r\n--test\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\nqa@example.test\r\n--test\r\nContent-Disposition: form-data; name=\"subject\"\r\n\r\nSynthetic\r\n--test\r\nContent-Disposition: form-data; name=\"text\"\r\n\r\nSynthetic body\r\n--test\r\nContent-Disposition: form-data; name=\"v:case\"\r\n\r\nsynthetic-variable\r\n--test\r\nContent-Disposition: form-data; name=\"h:X-Trace\"\r\n\r\nsynthetic-header\r\n--test--\r\n", "multipart/form-data; boundary=test", mailgun.CreateMessage, true, http.StatusOK, 1, func(env string) (int, error) {
			items, err := storage.ListEnvironmentMessages(env, 0, 0, 100)
			return len(items), err
		}},
		{"mailgun-mime", "/v3/example.test/messages.mime", "--test\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\nqa@example.test\r\n--test\r\nContent-Disposition: form-data; name=\"message\"; filename=\"message.eml\"\r\n\r\nFrom: sender@example.test\r\nTo: qa@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic body\r\n--test\r\nContent-Disposition: form-data; name=\"h:X-Trace\"\r\n\r\nsynthetic-header\r\n--test--\r\n", "multipart/form-data; boundary=test", mailgun.CreateMIMEMessage, true, http.StatusOK, 1, func(env string) (int, error) {
			items, err := storage.ListEnvironmentMessages(env, 0, 0, 100)
			return len(items), err
		}},
		{"postmark", "/email", `{"From":"sender@example.test","To":"qa@example.test","Subject":"Synthetic","TextBody":"synthetic body"}`, "application/json", postmark.CreateMessage, false, http.StatusOK, 1, func(env string) (int, error) {
			items, err := storage.ListEnvironmentMessages(env, 0, 0, 100)
			return len(items), err
		}},
		{"postmark-batch", "/email/batch", `[{"From":"sender@example.test","To":"qa@example.test","Subject":"One","TextBody":"body"},{"From":"sender@example.test","To":"qa@example.test","Subject":"Two","TextBody":"body"}]`, "application/json", postmark.CreateBatch, false, http.StatusOK, 2, func(env string) (int, error) {
			items, err := storage.ListEnvironmentMessages(env, 0, 0, 100)
			return len(items), err
		}},
		{"twilio", "/2010-04-01/Accounts/ACtest/Messages.json", url.Values{"From": {"+15550000001"}, "To": {"+15550000002"}, "Body": {"synthetic body"}}.Encode(), "application/x-www-form-urlencoded", twilio.CreateMessage, true, http.StatusCreated, 1, func(env string) (int, error) {
			items, err := storage.ListEnvironmentSMS(env, 0, 100)
			return len(items), err
		}},
		{"oursms", "/msgs/sms", `{"src":"MIM","dests":["+15550000001","+15550000002"],"body":"synthetic body"}`, "application/json", oursms.CreateMessage, false, http.StatusAccepted, 2, func(env string) (int, error) {
			items, err := storage.ListEnvironmentSMS(env, 0, 100)
			return len(items), err
		}},
		{"mim-sms", "/msgs/mim", `{"msg":"synthetic body","numbers":"+15550000001,+15550000002","username":"synthetic"}`, "application/json", oursms.CreateMIMMessage, false, http.StatusAccepted, 2, func(env string) (int, error) {
			items, err := storage.ListEnvironmentSMS(env, 0, 100)
			return len(items), err
		}},
		{"webhook", "/capture", "synthetic body", "text/plain", webhookd.CaptureHandler, false, http.StatusOK, 1, func(env string) (int, error) {
			items, err := storage.ListEnvironmentWebhooks(env, 0, 100)
			return len(items), err
		}},
	}
	for _, adapter := range adapters {
		for _, scenario := range []string{"active", "revoked", "expired", "downgraded", "moved"} {
			t.Run(adapter.name+"/"+scenario, func(t *testing.T) {
				token, secret, err := storage.IssueServiceToken(ctx, environments[0], "synthetic", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				before, err := adapter.count(environments[0])
				if err != nil {
					t.Fatal(err)
				}
				body := &pausedCaptureBody{reader: strings.NewReader(adapter.body), entered: make(chan struct{}), release: make(chan struct{})}
				request := httptest.NewRequest(http.MethodPost, adapter.path, body)
				request.RemoteAddr = "127.0.0.1:1234"
				request.Header.Set("Content-Type", adapter.contentType)
				if adapter.basic {
					account := "ACtest"
					if adapter.name == "mailgun" || adapter.name == "mailgun-mime" {
						account = "api"
					} else {
						request = mux.SetURLVars(request, map[string]string{"AccountSid": account})
					}
					request.SetBasicAuth(account, secret)
				} else if adapter.name == "postmark" || adapter.name == "postmark-batch" {
					request.Header.Set("X-Postmark-Server-Token", secret)
				} else if adapter.name == "mim-sms" {
					request.Header.Set("X-API-Key", secret)
				} else {
					request.Header.Set("Authorization", "Bearer "+secret)
				}
				result := make(chan *httptest.ResponseRecorder, 1)
				go func() {
					response := httptest.NewRecorder()
					adapter.handler(response, request)
					result <- response
				}()
				select {
				case <-body.entered:
				case <-time.After(5 * time.Second):
					close(body.release)
					t.Fatal("capture did not reach its body read")
				}
				switch scenario {
				case "revoked":
					err = storage.RevokeServiceToken(ctx, environments[0], token.ID)
				case "expired":
					_, err = otherDB.ExecContext(ctx, `UPDATE service_tokens SET Expires = 0 WHERE ID = ?`, token.ID)
				case "downgraded":
					_, err = otherDB.ExecContext(ctx, `UPDATE service_tokens SET Role = ? WHERE ID = ?`, string(access.Viewer), token.ID)
				case "moved":
					_, err = otherDB.ExecContext(ctx, `UPDATE service_tokens SET EnvironmentID = ? WHERE ID = ?`, environments[1], token.ID)
				}
				close(body.release)
				if err != nil {
					t.Fatal(err)
				}
				var response *httptest.ResponseRecorder
				select {
				case response = <-result:
				case <-time.After(5 * time.Second):
					t.Fatal("capture did not finish")
				}
				want := http.StatusUnauthorized
				if scenario == "active" {
					want = adapter.want
				}
				if response.Code != want {
					t.Errorf("status after %s = %d, want %d", scenario, response.Code, want)
				}
				after, err := adapter.count(environments[0])
				if err != nil {
					t.Fatal(err)
				}
				increment := 0
				if scenario == "active" {
					increment = adapter.accepted
				}
				if after != before+increment {
					t.Errorf("capture count after %s = %d, want %d", scenario, after, before+increment)
				}
				other, err := adapter.count(environments[1])
				if err != nil || other != 0 {
					t.Errorf("capture crossed environments: count=%d error=%v", other, err)
				}
				if strings.Contains(response.Body.String(), secret) {
					t.Error("response exposed a service credential")
				}
			})
		}
	}
}
