package webhookd

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestWebhookTargetFidelityFromListener(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen, oldDefault := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = oldDB, oldTenant, oldLocal, oldOpen, oldDefault
			})
			config.Database, config.TenantID = filepath.Join(t.TempDir(), "target.db"), ""
			config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = mode == "local", mode == "open", ""
			setup()
			defer storage.Close()
			ctx := context.Background()
			var env, otherEnv, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic targets")
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"Visible", "Other"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatal("missing synthetic environment")
					}
					if env == "" {
						env = envs[0].ID
					} else {
						otherEnv = envs[0].ID
					}
				}
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				} else {
					actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open", Admin: true})
					_, err = storage.CreateHTTPMockRule(actor, env, storage.HTTPMockRule{Method: "POST", Path: "/encoded/a/b", Status: 202, ContentType: "text/plain", Body: "synthetic"})
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			server := httptest.NewServer(http.HandlerFunc(CaptureHandler))
			defer server.Close()
			body := append([]byte{0xff, 0x00}, []byte(`Needle_100%\مرحبا`)...)
			request, err := http.NewRequest(http.MethodPost, server.URL+"/encoded/a%2Fb?run=one", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			request.Host = "target.example.test:8443"
			request.Header.Set("Content-Type", "application/octet-stream")
			request.Header.Set("X-Synthetic", "visible")
			if mode == "local" {
				request.Header.Set("Authorization", "Bearer "+secret)
			} else if mode == "open" {
				request.Header.Set("X-DevLab-Environment", env)
			}
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
			want := http.StatusOK
			if mode == "open" {
				want = http.StatusAccepted
			}
			if response.StatusCode != want {
				t.Fatalf("capture response = %d, want %d", response.StatusCode, want)
			}
			var items []storage.WebhookRequestSummary
			if mode == "standalone" {
				items, err = storage.ListWebhooks(0, 10)
			} else {
				items, err = storage.ListEnvironmentWebhooks(env, 0, 10)
			}
			if err != nil || len(items) != 1 {
				t.Fatalf("capture count = %d, error %v", len(items), err)
			}
			captured, err := storage.GetWebhook(items[0].ID)
			if err != nil || captured.Path != "/encoded/a/b" || captured.EscapedPath != "/encoded/a%2Fb" || captured.Authority != "target.example.test:8443" || captured.Query != "run=one" || captured.Body != string(body) {
				t.Fatalf("captured target or body changed: %+v, %v", captured, err)
			}
			if _, ok := captured.Headers["Host"]; ok {
				t.Fatal("authority was invented as a captured header")
			}
			if mode == "standalone" {
				for _, query := range []string{"target.example.test", "a%2Fb"} {
					found, count, err := storage.SearchWebhooks(query, 0, 10)
					if err != nil || count != 1 || len(found) != 1 || found[0].ID != items[0].ID {
						t.Fatalf("standalone target search %q returned %d, %v", query, count, err)
					}
				}
			} else {
				for _, query := range []string{"target.example.test", "a%2Fb", `needle_100%\مرحبا`} {
					found, count, err := storage.SearchEnvironmentWebhooks(env, query, 0, 10)
					if err != nil || count != 1 || len(found) != 1 || found[0].ID != items[0].ID {
						t.Fatalf("scoped search %q returned %d, %v", query, count, err)
					}
					found, count, err = storage.SearchEnvironmentWebhooks(otherEnv, query, 0, 10)
					if err != nil || count != 0 || len(found) != 0 {
						t.Fatal("target or body search crossed environments")
					}
				}
				for _, query := range []string{"needleX100%", `needle_100%\مختلف`} {
					_, count, err := storage.SearchEnvironmentWebhooks(env, query, 0, 10)
					if err != nil || count != 0 {
						t.Fatal("literal body search matched a decoy")
					}
				}
			}
		})
	}
}
