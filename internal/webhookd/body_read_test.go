package webhookd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

type failingWebhookBody struct {
	partial string
	read    bool
	closed  bool
}

func (body *failingWebhookBody) Read(buffer []byte) (int, error) {
	body.read = true
	return copy(buffer, body.partial), errors.New("synthetic-private-read-error")
}

func (body *failingWebhookBody) Close() error {
	body.closed = true
	return nil
}

func TestWebhookCaptureTruncatedSocketBody(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	config.Database, config.TenantID = filepath.Join(t.TempDir(), "webhook-truncated-socket.db"), ""
	config.LocalAuth, config.OpenWorkspace = false, false
	setup()
	defer storage.Close()
	server := httptest.NewServer(http.HandlerFunc(CaptureHandler))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := net.DialTimeout("tcp", target.Host, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(connection, "POST /capture HTTP/1.1\r\nHost: %s\r\nContent-Length: 30\r\nConnection: close\r\n\r\npartial", target.Host); err != nil {
		t.Fatal(err)
	}
	if err := connection.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("truncated HTTP request returned %d", response.StatusCode)
	}
	stats, err := storage.GetWebhookMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatal("truncated HTTP request left a capture")
	}
}

func TestWebhookCapturePreservesBodySizePolicy(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen, oldDefault := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = oldDB, oldTenant, oldLocal, oldOpen, oldDefault
			})
			config.Database, config.TenantID = filepath.Join(t.TempDir(), "webhook-size.db"), ""
			config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = mode == "local", mode == "open", ""
			setup()
			defer storage.Close()
			r := httptest.NewRequest(http.MethodPost, "/oversized", strings.NewReader(strings.Repeat("x", storage.MaxWebhookBodyBytes+1)))
			r.RemoteAddr = "127.0.0.1:1234"
			if mode == "local" {
				_, secret, err := storage.IssueServiceToken(context.Background(), storage.LegacyEnvironmentID, "writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				r.Header.Set("Authorization", "Bearer "+secret)
			}
			w := httptest.NewRecorder()
			CaptureHandler(w, r)
			stats, err := storage.GetWebhookMailboxStats()
			if err != nil {
				t.Fatal(err)
			}
			if mode != "standalone" {
				if w.Code != http.StatusRequestEntityTooLarge || stats.Total != 0 {
					t.Fatal("oversized scoped body was not rejected")
				}
				return
			}
			messages, err := storage.ListWebhooks(0, 1)
			if w.Code != http.StatusOK || stats.Total != 1 || err != nil || len(messages) != 1 || messages[0].BodySize != storage.MaxWebhookBodyBytes {
				t.Fatal("standalone body truncation changed")
			}
		})
	}
}

func TestWebhookCaptureRejectsIncompleteBodyAndRecovers(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			oldDB, oldTenant, oldLocal, oldOpen, oldDefault := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment
			t.Cleanup(func() {
				config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = oldDB, oldTenant, oldLocal, oldOpen, oldDefault
			})
			config.Database, config.TenantID = filepath.Join(t.TempDir(), "webhook-body-read.db"), ""
			config.LocalAuth, config.OpenWorkspace, config.OpenCaptureEnvironment = mode == "local", mode == "open", ""
			setup()
			defer storage.Close()

			var environment, other, secret string
			if mode != "standalone" {
				ctx := context.Background()
				group, err := storage.CreateGroup(ctx, "Synthetic webhook reads")
				if err != nil {
					t.Fatal(err)
				}
				for index, destination := range []*string{&environment, &other} {
					project, err := storage.CreateProject(ctx, group.ID, []string{"First", "Second"}[index])
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatal("synthetic environment was not created")
					}
					*destination = envs[0].ID
				}
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, environment, "writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			request := func(body *failingWebhookBody, credential string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, "/capture?synthetic=1", nil)
				r.RemoteAddr = "127.0.0.1:1234"
				r.Body = body
				if mode == "open" {
					r.Header.Set(serviceauth.OpenEnvironmentHeader, environment)
				}
				if credential != "" {
					r.Header.Set("Authorization", "Bearer "+credential)
				}
				w := httptest.NewRecorder()
				CaptureHandler(w, r)
				return w
			}
			if mode == "local" {
				unauthorized := &failingWebhookBody{partial: "synthetic-private-body"}
				if response := request(unauthorized, "invalid"); response.Code != http.StatusUnauthorized || unauthorized.read {
					t.Fatal("unauthorized request reached the body reader")
				}
			}
			for _, partial := range []string{"synthetic-private-body", ""} {
				body := &failingWebhookBody{partial: partial}
				response := request(body, secret)
				if response.Code != http.StatusBadRequest || !body.read || !body.closed {
					messages, _ := storage.ListWebhooks(0, 10)
					storedPartial := false
					for _, summary := range messages {
						message, err := storage.GetWebhook(summary.ID)
						storedPartial = storedPartial || err == nil && message.Body == partial
					}
					t.Fatalf("incomplete body returned %d, read=%t, closed=%t, stored partial=%t", response.Code, body.read, body.closed, storedPartial)
				}
				if strings.Contains(response.Body.String(), "synthetic-private") {
					t.Fatal("read failure exposed the body or error")
				}
			}
			stats, err := storage.GetWebhookMailboxStats()
			if err != nil || stats.Total != 0 {
				t.Fatal("incomplete request left a capture")
			}
			r := httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader("synthetic complete body"))
			r.RemoteAddr = "127.0.0.1:1234"
			if mode == "open" {
				r.Header.Set(serviceauth.OpenEnvironmentHeader, environment)
			}
			if secret != "" {
				r.Header.Set("Authorization", "Bearer "+secret)
			}
			response := httptest.NewRecorder()
			CaptureHandler(response, r)
			if response.Code != http.StatusOK {
				t.Fatalf("complete request did not recover: %d", response.Code)
			}
			var messages []storage.WebhookRequestSummary
			if mode == "standalone" {
				messages, err = storage.ListWebhooks(0, 10)
			} else {
				messages, err = storage.ListEnvironmentWebhooks(environment, 0, 10)
				foreign, foreignErr := storage.ListEnvironmentWebhooks(other, 0, 10)
				if foreignErr != nil || len(foreign) != 0 {
					t.Fatal("capture crossed environments")
				}
			}
			if err != nil || len(messages) != 1 {
				t.Fatal("complete request was not captured once")
			}
			message, err := storage.GetWebhook(messages[0].ID)
			if err != nil || message.Body != "synthetic complete body" {
				t.Fatal("complete request body changed after recovery")
			}
		})
	}
}
