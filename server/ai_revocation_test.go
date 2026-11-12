package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestAIRechecksAccessAndRecord(t *testing.T) {
	for _, action := range []string{"summary", "test-ideas"} {
		t.Run(action, func(t *testing.T) { testAIRechecksAccessAndRecord(t, action) })
	}
}

func testAIRechecksAccessAndRecord(t *testing.T, action string) {
	for _, scenario := range []string{"project role revoked", "record deleted", "provider failure after record deleted", "local account disabled", "local password reset", "service token revoked", "service token active"} {
		t.Run(scenario, func(t *testing.T) {
			setup()
			defer storage.Close()
			previousAI, previousCatalog := config.AI, config.AICatalog
			defer func() { config.AI, config.AICatalog = previousAI, previousCatalog }()

			ctx := context.Background()
			if err := storage.CreateLocalUser(ctx, "alice", "synthetic-test-password"); err != nil {
				t.Fatal(err)
			}
			principal, err := storage.AuthenticateLocalUser(ctx, "alice", "synthetic-test-password")
			if err != nil {
				t.Fatal(err)
			}
			group, err := storage.CreateGroup(ctx, "AI revocation test")
			if err != nil {
				t.Fatal(err)
			}
			project, err := storage.CreateProject(ctx, group.ID, "Project")
			if err != nil {
				t.Fatal(err)
			}
			if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "alice"); err != nil {
				t.Fatal(err)
			}
			if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, "alice", access.Viewer); err != nil {
				t.Fatal(err)
			}
			envs, err := storage.ListProjectEnvironments(ctx, project.ID)
			if err != nil || len(envs) != 1 {
				t.Fatalf("project environment: %v", err)
			}
			id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/synthetic", "", nil, []byte("selected synthetic data"), "text/plain", "")
			if err != nil {
				t.Fatal(err)
			}
			var service websession.ServicePrincipal
			if strings.HasPrefix(scenario, "service token ") {
				token, _, err := storage.IssueServiceToken(ctx, envs[0].ID, "synthetic client", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				service = websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
			}

			mutated := make(chan error, 1)
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				switch scenario {
				case "project role revoked":
					mutated <- storage.RevokeProjectRole(ctx, project.ID, websession.LocalIssuer, "alice")
				case "record deleted":
					mutated <- storage.DeleteWebhook(id)
				case "provider failure after record deleted":
					mutated <- storage.DeleteWebhook(id)
					http.Error(w, "synthetic model failure", http.StatusServiceUnavailable)
					return
				case "local account disabled":
					mutated <- storage.DisableLocalUser(ctx, "alice")
				case "local password reset":
					mutated <- storage.ResetLocalPassword(ctx, "alice", "synthetic-replacement-password")
				case "service token revoked":
					mutated <- storage.RevokeServiceToken(ctx, envs[0].ID, service.ID)
				case "service token active":
					mutated <- nil
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"synthetic model response"}}]}`))
			}))
			defer provider.Close()
			config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
			config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
			if err != nil {
				t.Fatal(err)
			}

			r := httptest.NewRequest(http.MethodPost, "/api/v1/environments/"+envs[0].ID+"/webhooks/"+id+"/"+action, nil)
			if strings.HasPrefix(scenario, "service token ") {
				r = r.WithContext(websession.WithServicePrincipal(r.Context(), service))
			} else {
				r = r.WithContext(websession.WithPrincipal(r.Context(), principal))
			}
			w := httptest.NewRecorder()
			apiRoutes().ServeHTTP(w, r)
			select {
			case err := <-mutated:
				if err != nil {
					t.Fatalf("change access during provider request: %v", err)
				}
			default:
				t.Fatal("provider was not contacted")
			}
			if scenario == "service token active" {
				if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "synthetic model response") {
					t.Fatalf("active service token did not receive summary: status=%d body=%q", w.Code, w.Body.String())
				}
			} else if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "synthetic model response") {
				t.Fatalf("summary returned after access or record removal: status=%d body=%q", w.Code, w.Body.String())
			}
		})
	}
}

func TestAIStopsAfterSessionLogout(t *testing.T) {
	for _, action := range []string{"summary", "test-ideas"} {
		t.Run(action, func(t *testing.T) { testAIStopsAfterSessionLogout(t, action) })
	}
}

func testAIStopsAfterSessionLogout(t *testing.T, action string) {
	setup()
	defer storage.Close()
	previousAI, previousCatalog := config.AI, config.AICatalog
	defer func() { config.AI, config.AICatalog = previousAI, previousCatalog }()
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "alice", "synthetic-test-password"); err != nil {
		t.Fatal(err)
	}
	group, err := storage.CreateGroup(ctx, "AI session test")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	id, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/synthetic", "", nil, []byte("selected synthetic data"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewUnstartedServer(nil)
	manager, err := websession.NewLocal("http://"+app.Listener.Addr().String(), "/", storage.AuthenticateLocalUser, storage.LocalUserActive)
	if err != nil {
		t.Fatal(err)
	}
	app.Config.Handler = manager.Wrap(apiRoutes())
	app.Start()
	defer app.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	form := url.Values{"username": {"alice"}, "password": {"synthetic-test-password"}}
	login, err := http.NewRequest(http.MethodPost, app.URL+"/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	login.Header.Set("Origin", app.URL)
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(login)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("login returned %d", response.StatusCode)
	}

	type logoutResult struct {
		err      error
		canceled bool
	}
	result := make(chan logoutResult, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			result <- logoutResult{err: err}
			return
		}
		logout, err := http.NewRequest(http.MethodPost, app.URL+"/auth/logout", nil)
		if err == nil {
			logout.Header.Set("Origin", app.URL)
			var response *http.Response
			response, err = client.Do(logout)
			if err == nil {
				response.Body.Close()
				if response.StatusCode != http.StatusNoContent {
					err = fmt.Errorf("logout returned %d", response.StatusCode)
				}
			}
		}
		canceled := false
		select {
		case <-r.Context().Done():
			canceled = true
		case <-time.After(time.Second):
		}
		result <- logoutResult{err: err, canceled: canceled}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"synthetic model response"}}]}`))
	}))
	defer provider.Close()
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "test-model"}
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, app.URL+"/api/v1/environments/"+envs[0].ID+"/webhooks/"+id+"/"+action, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", app.URL)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	outcome := <-result
	if outcome.err != nil || !outcome.canceled {
		t.Fatalf("logout did not cancel provider request: %+v", outcome)
	}
	if response.StatusCode != http.StatusNotFound || strings.Contains(string(body), "synthetic model response") {
		t.Fatalf("summary returned after logout: status=%d body=%q", response.StatusCode, body)
	}
}
