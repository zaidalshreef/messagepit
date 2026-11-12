package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/oursms"
	"github.com/coreydaley/messagepit/internal/sendgrid"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/coreydaley/messagepit/internal/webhookd"
	"github.com/gorilla/mux"
)

func TestOpenWorkspaceProjectsCaptureAndAIWithoutCredentials(t *testing.T) {
	oldOpen, oldLocal, oldEnvironment := config.OpenWorkspace, config.LocalAuth, config.OpenCaptureEnvironment
	oldDB, oldManager, oldAI, oldCatalog := config.Database, sessionManager, config.AI, config.AICatalog
	config.OpenWorkspace, config.LocalAuth, config.OpenCaptureEnvironment = true, false, ""
	t.Cleanup(func() {
		config.OpenWorkspace, config.LocalAuth, config.OpenCaptureEnvironment = oldOpen, oldLocal, oldEnvironment
		config.Database, sessionManager, config.AI, config.AICatalog = oldDB, oldManager, oldAI, oldCatalog
	})
	setup()
	defer storage.Close()
	if err := InitSharedAuth(context.Background()); err != nil || sessionManager == nil {
		t.Fatalf("open workspace required an account: %v", err)
	}
	router := sessionManager.WrapOpen(apiRoutes())
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "192.0.2.20:1234"
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := call(http.MethodGet, "/api/v1/me", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "messagepit:open") {
		t.Fatalf("open identity returned %d: %s", w.Code, w.Body.String())
	}
	w := call(http.MethodPost, "/api/v1/groups", `{"name":"Open test"}`)
	var group storage.Group
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &group) != nil {
		t.Fatalf("create group: %d %s", w.Code, w.Body.String())
	}
	w = call(http.MethodPost, "/api/v1/groups/"+group.ID+"/projects", `{"name":"Synthetic"}`)
	var project storage.Project
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &project) != nil {
		t.Fatalf("create project: %d %s", w.Code, w.Body.String())
	}
	envs, err := storage.ListProjectEnvironments(context.Background(), project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environments: %v", err)
	}
	env := envs[0].ID
	type adapter struct {
		name, path, body, contentType string
		handler                       http.HandlerFunc
		want                          int
	}
	adapters := []adapter{
		{"sendgrid", "/v3/mail/send", `{"from":{"email":"a@example.test"},"subject":"open-capture","personalizations":[{"to":[{"email":"b@example.test"}]}],"content":[{"type":"text/plain","value":"open-capture"}]}`, "application/json", sendgrid.CreateMessage, http.StatusAccepted},
		{"twilio", "/2010-04-01/Accounts/ACtest/Messages.json", url.Values{"From": {"a"}, "To": {"b"}, "Body": {"open-capture"}}.Encode(), "application/x-www-form-urlencoded", twilio.CreateMessage, http.StatusCreated},
		{"oursms", "/msgs/sms", `{"src":"a","dests":["b"],"body":"open-capture"}`, "application/json", oursms.CreateMessage, http.StatusAccepted},
		{"webhook", "/capture", "open-capture", "text/plain", webhookd.CaptureHandler, http.StatusOK},
	}
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, a.path, strings.NewReader(a.body))
			r.RemoteAddr = "192.0.2.20:1234"
			r.Header.Set("Content-Type", a.contentType)
			r.Header.Set(serviceauth.OpenEnvironmentHeader, env)
			if a.name == "twilio" {
				r = mux.SetURLVars(r, map[string]string{"AccountSid": "ACtest"})
			}
			w := httptest.NewRecorder()
			a.handler(w, r)
			if w.Code != a.want {
				t.Fatalf("credential-free capture returned %d: %s", w.Code, w.Body.String())
			}
		})
	}
	bad := httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader("must not be stored"))
	bad.Header.Set(serviceauth.OpenEnvironmentHeader, "unknown-environment")
	badResult := httptest.NewRecorder()
	webhookd.CaptureHandler(badResult, bad)
	if badResult.Code != http.StatusBadRequest || !strings.Contains(badResult.Body.String(), "invalid capture environment") {
		t.Fatalf("unknown environment returned %d", badResult.Code)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	failed := httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader("must not be stored")).WithContext(canceled)
	failed.Header.Set(serviceauth.OpenEnvironmentHeader, env)
	failedResult := httptest.NewRecorder()
	webhookd.CaptureHandler(failedResult, failed)
	if failedResult.Code != http.StatusInternalServerError {
		t.Fatalf("environment lookup failure returned %d", failedResult.Code)
	}
	hooks, err := storage.ListEnvironmentWebhooks(env, 0, 10)
	if err != nil || len(hooks) != 1 {
		t.Fatalf("webhook capture: %v", err)
	}
	w = call(http.MethodGet, "/api/v1/environments/"+env+"/search?query=open-capture", "")
	if w.Code != http.StatusOK {
		t.Fatalf("open search returned %d", w.Code)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"synthetic AI summary"}}]}`))
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	w = call(http.MethodPost, "/api/v1/environments/"+env+"/webhooks/"+hooks[0].ID+"/summary", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "synthetic AI summary") {
		t.Fatalf("open AI request returned %d: %s", w.Code, w.Body.String())
	}
}
