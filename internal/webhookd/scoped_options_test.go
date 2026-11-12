package webhookd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScopedOptionsCaptureUsesEnvironmentCredential(t *testing.T) {
	setup()
	defer storage.Close()
	previousAuth, previousOpen := config.LocalAuth, config.OpenWorkspace
	config.LocalAuth, config.OpenWorkspace = true, false
	defer func() { config.LocalAuth, config.OpenWorkspace = previousAuth, previousOpen }()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "OPTIONS capture")
	if err != nil {
		t.Fatal(err)
	}
	var environments, writers []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("synthetic project has no environment")
		}
		_, secret, err := storage.IssueServiceToken(ctx, envs[0].ID, "writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		environments, writers = append(environments, envs[0].ID), append(writers, secret)
	}
	_, viewer, err := storage.IssueServiceToken(ctx, environments[0], "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	request := func(secret string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodOptions, "/events/option?run=synthetic", strings.NewReader("synthetic options payload"))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://app.example.test")
		r.Header.Set("X-Synthetic-Header", "visible")
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		CaptureHandler(w, r)
		return w
	}
	for _, secret := range []string{"", "invalid", viewer} {
		if w := request(secret); w.Code != http.StatusUnauthorized {
			t.Errorf("non-writer OPTIONS status = %d, want 401", w.Code)
		}
	}
	for _, secret := range writers {
		if w := request(secret); w.Code != http.StatusOK {
			t.Errorf("authorized OPTIONS status = %d, want 200", w.Code)
		}
	}
	for _, env := range environments {
		messages, err := storage.ListEnvironmentWebhooks(env, 0, 10)
		if err != nil || len(messages) != 1 {
			t.Fatalf("environment capture count = %d, error = %v", len(messages), err)
		}
		message, err := storage.GetWebhook(messages[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if message.Method != http.MethodOptions || message.Path != "/events/option" || message.Query != "run=synthetic" || message.Body != "synthetic options payload" || http.Header(message.Headers).Get("X-Synthetic-Header") != "visible" {
			t.Fatal("captured OPTIONS did not retain the request")
		}
		for name := range message.Headers {
			if strings.EqualFold(name, "Authorization") {
				t.Fatal("captured OPTIONS retained its service credential")
			}
		}
	}
}

func TestOpenWorkspaceOptionsUsesRequestedEnvironment(t *testing.T) {
	setup()
	defer storage.Close()
	previousAuth, previousOpen := config.LocalAuth, config.OpenWorkspace
	config.LocalAuth, config.OpenWorkspace = false, true
	defer func() { config.LocalAuth, config.OpenWorkspace = previousAuth, previousOpen }()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Open OPTIONS capture")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Selected project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("synthetic project has no environment")
	}
	request := func(environment string) int {
		r := httptest.NewRequest(http.MethodOptions, "/open/options", strings.NewReader("open-options-body"))
		r.Header.Set("Origin", "http://app.example.test")
		r.Header.Set(serviceauth.OpenEnvironmentHeader, environment)
		w := httptest.NewRecorder()
		CaptureHandler(w, r)
		return w.Code
	}
	if got := request("missing-environment"); got != http.StatusBadRequest {
		t.Errorf("unknown environment OPTIONS status = %d, want 400", got)
	}
	if got := request(envs[0].ID); got != http.StatusOK {
		t.Errorf("selected environment OPTIONS status = %d, want 200", got)
	}
	messages, err := storage.ListEnvironmentWebhooks(envs[0].ID, 0, 10)
	if err != nil || len(messages) != 1 {
		t.Fatalf("selected environment capture count = %d, error = %v", len(messages), err)
	}
	message, err := storage.GetWebhook(messages[0].ID)
	if err != nil || message.Method != http.MethodOptions || message.Body != "open-options-body" {
		t.Fatal("selected environment did not retain the OPTIONS request")
	}
	legacy, err := storage.ListEnvironmentWebhooks(storage.LegacyEnvironmentID, 0, 10)
	if err != nil || len(legacy) != 0 {
		t.Fatalf("OPTIONS unexpectedly appeared in the default environment: %d, %v", len(legacy), err)
	}
}
